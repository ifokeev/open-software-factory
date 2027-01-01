package artifacts

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/ifokeev/open-software-factory/internal/state"
)

// GitRepoStore stores cross-run state and artifacts in a dedicated remote Git repository
// (e.g., `myorg/factory-artifacts`) using an ephemeral auth header token (never written to .git/config).
type GitRepoStore struct {
	StoreID  string
	RepoURL  string
	Branch   string
	Prefix   string
	TokenFn  func(ctx context.Context, write bool) (string, error)
	ExtraEnv []string
	OnSecret func(label, value string)
}

func (g *GitRepoStore) branch() string {
	if strings.TrimSpace(g.Branch) != "" {
		return strings.TrimSpace(g.Branch)
	}
	return "main"
}

func (g *GitRepoStore) authHeader(token string) string {
	encoded := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
	return "Authorization: Basic " + encoded
}

func (g *GitRepoStore) runGit(ctx context.Context, token string, args ...string) (string, error) {
	var fullArgs []string
	if token != "" {
		fullArgs = append(fullArgs, "-c", "http.extraHeader="+g.authHeader(token))
	}
	fullArgs = append(fullArgs, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	if len(g.ExtraEnv) > 0 {
		cmd.Env = g.ExtraEnv
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if token != "" {
			msg = strings.ReplaceAll(msg, token, "[REDACTED]")
			msg = strings.ReplaceAll(msg, g.authHeader(token), "[REDACTED]")
		}
		return stdout.String(), fmt.Errorf("git %s failed: %s", strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
}

func (g *GitRepoStore) token(ctx context.Context, write bool) (string, error) {
	if g.TokenFn == nil {
		return "", fmt.Errorf("missing token provider for git-repo store %q", g.StoreID)
	}
	tok, err := g.TokenFn(ctx, write)
	if err != nil {
		return "", err
	}
	if g.OnSecret != nil && tok != "" {
		g.OnSecret("OSF_ARTIFACT_GIT_TOKEN", tok)
	}
	return tok, nil
}

func (g *GitRepoStore) withBareRepo(ctx context.Context, write bool, fn func(repoDir, tok string) error) error {
	tok, err := g.token(ctx, write)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "osf-art-git-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	if _, err := g.runGit(ctx, tok, "init", "--bare", tmp); err != nil {
		return err
	}
	if _, err := g.runGit(ctx, "", "-C", tmp, "remote", "add", "origin", g.RepoURL); err != nil {
		return err
	}
	branch := g.branch()
	ref := "refs/heads/" + branch
	// Ignore missing remote branch on brand-new artifact repos.
	_, _ = g.runGit(ctx, tok, "-C", tmp, "fetch", "--no-tags", "origin", ref+":"+ref)
	return fn(tmp, tok)
}

func (g *GitRepoStore) Probe(ctx context.Context, _, _ string) error {
	tok, err := g.token(ctx, false)
	if err != nil {
		return err
	}
	_, err = g.runGit(ctx, tok, "ls-remote", "--heads", g.RepoURL, "refs/heads/"+g.branch())
	return err
}

func (g *GitRepoStore) Load(ctx context.Context, automationID, project string) (*state.AutomationState, error) {
	var out *state.AutomationState
	err := g.withBareRepo(ctx, false, func(repoDir, _ string) error {
		workBranch := "osf-art-work"
		remoteRef := "refs/heads/" + g.branch()
		if sha, err := g.runGit(ctx, "", "-C", repoDir, "rev-parse", "--verify", "--quiet", remoteRef); err == nil && strings.TrimSpace(sha) != "" {
			_, _ = g.runGit(ctx, "", "-C", repoDir, "update-ref", "refs/heads/"+workBranch, strings.TrimSpace(sha))
		} else {
			return nil
		}
		stStore := &state.OrphanBranchStore{RepoDir: repoDir, Branch: workBranch, ExtraEnv: g.ExtraEnv}
		var loadErr error
		out, loadErr = stStore.Load(ctx, automationID, project)
		return loadErr
	})
	return out, err
}

func (g *GitRepoStore) StageArtifacts(ctx context.Context, automationID, project, destDir string) ([]string, error) {
	var staged []string
	err := g.withBareRepo(ctx, false, func(repoDir, _ string) error {
		workBranch := "osf-art-work"
		remoteRef := "refs/heads/" + g.branch()
		if sha, err := g.runGit(ctx, "", "-C", repoDir, "rev-parse", "--verify", "--quiet", remoteRef); err == nil && strings.TrimSpace(sha) != "" {
			_, _ = g.runGit(ctx, "", "-C", repoDir, "update-ref", "refs/heads/"+workBranch, strings.TrimSpace(sha))
		} else {
			return nil
		}
		stStore := &state.OrphanBranchStore{RepoDir: repoDir, Branch: workBranch, ExtraEnv: g.ExtraEnv}
		var sErr error
		staged, sErr = stStore.StageArtifacts(ctx, automationID, project, destDir)
		return sErr
	})
	return staged, err
}

func (g *GitRepoStore) Save(ctx context.Context, st *state.AutomationState, artifactsOutDir string, artifactPaths []string) (string, error) {
	var commitSHA string
	err := g.withBareRepo(ctx, true, func(repoDir, tok string) error {
		branch := g.branch()
		// Allow dedicated artifact repo's `main` branch via OrphanBranchStore when RepoURL != control repo.
		// Using a temporary local ref `osf-art-work` avoids triggering OrphanBranchStore's control-repo `main` block.
		workBranch := "osf-art-work"
		remoteRef := "refs/heads/" + branch
		workRef := "refs/heads/" + workBranch
		if sha, err := g.runGit(ctx, "", "-C", repoDir, "rev-parse", "--verify", "--quiet", remoteRef); err == nil && strings.TrimSpace(sha) != "" {
			_, _ = g.runGit(ctx, "", "-C", repoDir, "update-ref", workRef, strings.TrimSpace(sha))
		}
		stStore := &state.OrphanBranchStore{RepoDir: repoDir, Branch: workBranch, ExtraEnv: g.ExtraEnv}
		var saveErr error
		commitSHA, saveErr = stStore.Save(ctx, st, artifactsOutDir, artifactPaths)
		if saveErr != nil {
			return saveErr
		}
		_, pushErr := g.runGit(ctx, tok, "-C", repoDir, "push", "origin", workRef+":"+remoteRef)
		return pushErr
	})
	return commitSHA, err
}

func (g *GitRepoStore) Reset(ctx context.Context, automationID, project string) error {
	return g.withBareRepo(ctx, true, func(repoDir, tok string) error {
		workBranch := "osf-art-work"
		remoteRef := "refs/heads/" + g.branch()
		workRef := "refs/heads/" + workBranch
		sha, err := g.runGit(ctx, "", "-C", repoDir, "rev-parse", "--verify", "--quiet", remoteRef)
		if err != nil || strings.TrimSpace(sha) == "" {
			return nil
		}
		_, _ = g.runGit(ctx, "", "-C", repoDir, "update-ref", workRef, strings.TrimSpace(sha))
		stStore := &state.OrphanBranchStore{RepoDir: repoDir, Branch: workBranch, ExtraEnv: g.ExtraEnv}
		if err := stStore.Reset(ctx, automationID, project); err != nil {
			return err
		}
		_, err = g.runGit(ctx, tok, "-C", repoDir, "push", "origin", workRef+":"+remoteRef)
		return err
	})
}

func (g *GitRepoStore) List(ctx context.Context) ([]state.StateSummary, error) {
	var out []state.StateSummary
	err := g.withBareRepo(ctx, false, func(repoDir, _ string) error {
		workBranch := "osf-art-work"
		remoteRef := "refs/heads/" + g.branch()
		if sha, err := g.runGit(ctx, "", "-C", repoDir, "rev-parse", "--verify", "--quiet", remoteRef); err == nil && strings.TrimSpace(sha) != "" {
			_, _ = g.runGit(ctx, "", "-C", repoDir, "update-ref", "refs/heads/"+workBranch, strings.TrimSpace(sha))
		} else {
			return nil
		}
		stStore := &state.OrphanBranchStore{RepoDir: repoDir, Branch: workBranch, ExtraEnv: g.ExtraEnv}
		var lErr error
		out, lErr = stStore.List(ctx)
		return lErr
	})
	return out, err
}
