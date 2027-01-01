package state

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var safeBranchPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/-]{0,63}$`)

// OrphanBranchStore persists automation state and artifacts on an isolated orphan Git branch
// (default `osf-state`) via pure Git plumbing (`GIT_INDEX_FILE` + `hash-object` + `commit-tree`),
// never touching the checked-out working tree or `main`/`master`.
type OrphanBranchStore struct {
	RepoDir  string
	Branch   string
	Remote   string
	Push     bool
	ExtraEnv []string
}

func (g *OrphanBranchStore) effectiveBranch() (string, error) {
	b := strings.TrimSpace(g.Branch)
	if b == "" {
		b = DefaultBranch
	}
	lower := strings.ToLower(b)
	if b == "main" || b == "master" || b == "HEAD" ||
		strings.Contains(b, "..") || strings.HasPrefix(b, "/") ||
		strings.HasPrefix(b, "-") || strings.HasPrefix(lower, ".github/") ||
		!safeBranchPattern.MatchString(b) {
		return "", fmt.Errorf("security policy denied: invalid or protected state branch %q", b)
	}
	return b, nil
}

func stateBlobPath(automationID, project string) (string, error) {
	if err := validateIdentifier("automationId", automationID); err != nil {
		return "", err
	}
	if err := validateIdentifier("project", project); err != nil {
		return "", err
	}
	return path.Join("state", automationID, project+".json"), nil
}

func artifactsPrefixPath(automationID, project string) (string, error) {
	if err := validateIdentifier("automationId", automationID); err != nil {
		return "", err
	}
	if err := validateIdentifier("project", project); err != nil {
		return "", err
	}
	return path.Join("state", automationID, project, "artifacts"), nil
}

func (g *OrphanBranchStore) runGit(ctx context.Context, extraEnv []string, stdin []byte, args ...string) (string, error) {
	if strings.TrimSpace(g.RepoDir) == "" {
		return "", fmt.Errorf("state RepoDir is required")
	}
	fullArgs := append([]string{"-C", g.RepoDir}, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	env := os.Environ()
	if len(g.ExtraEnv) > 0 {
		env = append([]string(nil), g.ExtraEnv...)
	}
	if len(extraEnv) > 0 {
		env = append(env, extraEnv...)
	}
	cmd.Env = env
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
}

func (g *OrphanBranchStore) resolveBranchHead(ctx context.Context, branch string) (string, bool, error) {
	ref := "refs/heads/" + branch
	out, err := g.runGit(ctx, nil, nil, "rev-parse", "--verify", "--quiet", ref)
	if err != nil {
		return "", false, nil
	}
	sha := strings.TrimSpace(out)
	if sha == "" {
		return "", false, nil
	}
	return sha, true, nil
}

func (g *OrphanBranchStore) Load(ctx context.Context, automationID, project string) (*AutomationState, error) {
	branch, err := g.effectiveBranch()
	if err != nil {
		return nil, err
	}
	blobPath, err := stateBlobPath(automationID, project)
	if err != nil {
		return nil, err
	}
	if _, exists, err := g.resolveBranchHead(ctx, branch); err != nil || !exists {
		return nil, err
	}

	raw, err := g.runGit(ctx, nil, nil, "show", "refs/heads/"+branch+":"+blobPath)
	if err != nil {
		return nil, nil
	}
	var st AutomationState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return nil, fmt.Errorf("parse state %s:%s: %w", branch, blobPath, err)
	}
	return &st, nil
}

func (g *OrphanBranchStore) StageArtifacts(ctx context.Context, automationID, project, destDir string) ([]string, error) {
	branch, err := g.effectiveBranch()
	if err != nil {
		return nil, err
	}
	prefix, err := artifactsPrefixPath(automationID, project)
	if err != nil {
		return nil, err
	}
	if _, exists, err := g.resolveBranchHead(ctx, branch); err != nil || !exists {
		return nil, err
	}

	lsOut, err := g.runGit(ctx, nil, nil, "ls-tree", "-r", "--name-only", "refs/heads/"+branch, prefix)
	if err != nil || strings.TrimSpace(lsOut) == "" {
		return nil, nil
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}

	var staged []string
	for _, line := range strings.Split(strings.TrimSpace(lsOut), "\n") {
		repoPath := strings.TrimSpace(line)
		if !strings.HasPrefix(repoPath, prefix+"/") {
			continue
		}
		rel := strings.TrimPrefix(repoPath, prefix+"/")
		cleanRel, err := ValidateRelativePath(rel)
		if err != nil {
			return nil, err
		}
		rawStr, err := g.runGit(ctx, nil, nil, "cat-file", "-p", "refs/heads/"+branch+":"+repoPath)
		if err != nil {
			return nil, err
		}
		dst := filepath.Join(destDir, filepath.FromSlash(cleanRel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dst, []byte(rawStr), 0o444); err != nil {
			return nil, err
		}
		staged = append(staged, cleanRel)
	}
	sort.Strings(staged)
	return staged, nil
}

func (g *OrphanBranchStore) Save(ctx context.Context, st *AutomationState, artifactsOutDir string, artifactPaths []string) (string, error) {
	if st == nil {
		return "", fmt.Errorf("nil state")
	}
	branch, err := g.effectiveBranch()
	if err != nil {
		return "", err
	}
	blobPath, err := stateBlobPath(st.AutomationID, st.Project)
	if err != nil {
		return "", err
	}
	artPrefix, err := artifactsPrefixPath(st.AutomationID, st.Project)
	if err != nil {
		return "", err
	}

	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return "", err
	}
	raw = append(raw, '\n')

	tmpIdxDir, err := os.MkdirTemp("", "osf-state-idx-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpIdxDir)
	idxPath := filepath.Join(tmpIdxDir, "index")
	idxEnv := []string{"GIT_INDEX_FILE=" + idxPath}

	parentSHA, exists, err := g.resolveBranchHead(ctx, branch)
	if err != nil {
		return "", err
	}
	if exists {
		if _, err := g.runGit(ctx, idxEnv, nil, "read-tree", "refs/heads/"+branch); err != nil {
			return "", err
		}
		// Clear old persisted artifact blobs for this automation+project before inserting updated ones.
		if len(artifactPaths) > 0 {
			existingFiles, _ := g.runGit(ctx, idxEnv, nil, "ls-files", artPrefix)
			var removeArgs []string
			for _, line := range strings.Split(strings.TrimSpace(existingFiles), "\n") {
				p := strings.TrimSpace(line)
				if p != "" {
					removeArgs = append(removeArgs, p)
				}
			}
			if len(removeArgs) > 0 {
				rmCmd := append([]string{"rm", "--cached", "-f", "--"}, removeArgs...)
				if _, err := g.runGit(ctx, idxEnv, nil, rmCmd...); err != nil {
					return "", err
				}
			}
		}
	}

	stateObj, err := g.runGit(ctx, idxEnv, raw, "hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	stateObj = strings.TrimSpace(stateObj)
	if _, err := g.runGit(ctx, idxEnv, nil, "update-index", "--add", "--cacheinfo", "100644,"+stateObj+","+blobPath); err != nil {
		return "", err
	}

	for _, rel := range artifactPaths {
		cleanRel, err := ValidateRelativePath(rel)
		if err != nil {
			return "", err
		}
		src := filepath.Join(artifactsOutDir, filepath.FromSlash(cleanRel))
		data, err := os.ReadFile(src)
		if err != nil {
			return "", err
		}
		objSHA, err := g.runGit(ctx, idxEnv, data, "hash-object", "-w", "--stdin")
		if err != nil {
			return "", err
		}
		repoTarget := path.Join(artPrefix, cleanRel)
		if _, err := g.runGit(ctx, idxEnv, nil, "update-index", "--add", "--cacheinfo", "100644,"+strings.TrimSpace(objSHA)+","+repoTarget); err != nil {
			return "", err
		}
	}

	msg := fmt.Sprintf("state(%s/%s): run %d", st.AutomationID, st.Project, st.RunCount)
	return g.commitTreeAndUpdateRef(ctx, idxEnv, branch, parentSHA, exists, msg)
}

func (g *OrphanBranchStore) Reset(ctx context.Context, automationID, project string) error {
	branch, err := g.effectiveBranch()
	if err != nil {
		return err
	}
	blobPath, err := stateBlobPath(automationID, project)
	if err != nil {
		return err
	}
	artPrefix, err := artifactsPrefixPath(automationID, project)
	if err != nil {
		return err
	}
	parentSHA, exists, err := g.resolveBranchHead(ctx, branch)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}

	tmpIdxDir, err := os.MkdirTemp("", "osf-state-reset-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpIdxDir)
	idxPath := filepath.Join(tmpIdxDir, "index")
	idxEnv := []string{"GIT_INDEX_FILE=" + idxPath}

	if _, err := g.runGit(ctx, idxEnv, nil, "read-tree", "refs/heads/"+branch); err != nil {
		return err
	}
	existingFiles, _ := g.runGit(ctx, idxEnv, nil, "ls-files", blobPath, artPrefix)
	var removeArgs []string
	for _, line := range strings.Split(strings.TrimSpace(existingFiles), "\n") {
		p := strings.TrimSpace(line)
		if p != "" {
			removeArgs = append(removeArgs, p)
		}
	}
	if len(removeArgs) == 0 {
		return nil
	}
	rmCmd := append([]string{"rm", "--cached", "-f", "--"}, removeArgs...)
	if _, err := g.runGit(ctx, idxEnv, nil, rmCmd...); err != nil {
		return err
	}

	_, err = g.commitTreeAndUpdateRef(ctx, idxEnv, branch, parentSHA, true, fmt.Sprintf("state(%s/%s): reset", automationID, project))
	return err
}

func (g *OrphanBranchStore) List(ctx context.Context) ([]StateSummary, error) {
	branch, err := g.effectiveBranch()
	if err != nil {
		return nil, err
	}
	if _, exists, err := g.resolveBranchHead(ctx, branch); err != nil || !exists {
		return nil, err
	}
	lsOut, err := g.runGit(ctx, nil, nil, "ls-tree", "-r", "--name-only", "refs/heads/"+branch, "state")
	if err != nil || strings.TrimSpace(lsOut) == "" {
		return nil, nil
	}

	var out []StateSummary
	for _, line := range strings.Split(strings.TrimSpace(lsOut), "\n") {
		repoPath := strings.TrimSpace(line)
		if !strings.HasSuffix(repoPath, ".json") {
			continue
		}
		parts := strings.Split(repoPath, "/")
		// Match `state/<automation>/<project>.json`.
		if len(parts) != 3 {
			continue
		}
		raw, err := g.runGit(ctx, nil, nil, "cat-file", "-p", "refs/heads/"+branch+":"+repoPath)
		if err != nil {
			continue
		}
		var st AutomationState
		if err := json.Unmarshal([]byte(raw), &st); err != nil {
			continue
		}
		out = append(out, summarizeState(&st))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AutomationID != out[j].AutomationID {
			return out[i].AutomationID < out[j].AutomationID
		}
		return out[i].Project < out[j].Project
	})
	return out, nil
}

func (g *OrphanBranchStore) commitTreeAndUpdateRef(ctx context.Context, idxEnv []string, branch, parentSHA string, hasParent bool, message string) (string, error) {
	treeSHA, err := g.runGit(ctx, idxEnv, nil, "write-tree")
	if err != nil {
		return "", err
	}
	treeSHA = strings.TrimSpace(treeSHA)

	commitArgs := []string{"commit-tree", treeSHA, "-m", message}
	if hasParent && parentSHA != "" {
		commitArgs = []string{"commit-tree", treeSHA, "-p", parentSHA, "-m", message}
	}
	authorEnv := append([]string(nil), idxEnv...)
	authorEnv = append(authorEnv,
		"GIT_AUTHOR_NAME=open-software-factory[bot]",
		"GIT_AUTHOR_EMAIL=open-software-factory[bot]@users.noreply.github.com",
		"GIT_COMMITTER_NAME=open-software-factory[bot]",
		"GIT_COMMITTER_EMAIL=open-software-factory[bot]@users.noreply.github.com",
	)
	commitSHA, err := g.runGit(ctx, authorEnv, nil, commitArgs...)
	if err != nil {
		return "", err
	}
	commitSHA = strings.TrimSpace(commitSHA)

	ref := "refs/heads/" + branch
	if hasParent && parentSHA != "" {
		if _, err := g.runGit(ctx, nil, nil, "update-ref", ref, commitSHA, parentSHA); err != nil {
			return "", err
		}
	} else {
		if _, err := g.runGit(ctx, nil, nil, "update-ref", ref, commitSHA); err != nil {
			return "", err
		}
	}

	if g.Push {
		remote := strings.TrimSpace(g.Remote)
		if remote == "" {
			remote = "origin"
		}
		if _, err := g.runGit(ctx, nil, nil, "push", remote, ref+":"+ref); err != nil {
			return "", err
		}
	}
	return commitSHA, nil
}
