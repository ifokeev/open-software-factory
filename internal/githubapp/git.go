package githubapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// ErrNoChanges indicates the agent exited cleanly without modifying any tracked or untracked files.
var ErrNoChanges = errors.New("no repository changes produced")

// GitBroker executes privileged Git clone, signature verification, diff-guard, and push operations
// strictly inside osf-broker so codex never holds a GitHub token.
type GitBroker struct {
	ExtraEnv []string
}

func basicAuthHeader(token string) string {
	encoded := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
	return "Authorization: Basic " + encoded
}

func (g *GitBroker) runGit(ctx context.Context, token string, args ...string) (string, error) {
	var fullArgs []string
	if token != "" {
		fullArgs = append(fullArgs, "-c", "http.extraHeader="+basicAuthHeader(token))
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
		// Never echo Authorization headers in errors.
		if token != "" {
			msg = strings.ReplaceAll(msg, token, "[REDACTED]")
			msg = strings.ReplaceAll(msg, basicAuthHeader(token), "[REDACTED]")
		}
		return stdout.String(), fmt.Errorf("git %s failed: %s", strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
}

// VerifyCommitSignature verifies that HEAD in factoryDir carries a valid cryptographic commit signature.
func (g *GitBroker) VerifyCommitSignature(ctx context.Context, factoryDir, allowedSignersFile string) error {
	var args []string
	if allowedSignersFile != "" {
		args = append(args, "-c", "gpg.ssh.allowedSignersFile="+allowedSignersFile)
	}
	args = append(args, "-C", factoryDir, "verify-commit", "HEAD")
	if _, err := g.runGit(ctx, "", args...); err != nil {
		return fmt.Errorf("signed commit verification failed for %s: %w", factoryDir, err)
	}
	return nil
}

// CloneAndBranch clones repoURL into destDir using an ephemeral auth header (never persisted in .git/config)
// and creates/checks out branchName from baseBranch.
func (g *GitBroker) CloneAndBranch(ctx context.Context, repoURL, token, destDir, branchName, baseBranch string) (string, error) {
	cloneArgs := []string{"clone", "--no-tags"}
	if baseBranch != "" {
		cloneArgs = append(cloneArgs, "--branch", baseBranch)
	}
	cloneArgs = append(cloneArgs, repoURL, destDir)

	if _, err := g.runGit(ctx, token, cloneArgs...); err != nil {
		return "", err
	}

	if _, err := g.runGit(ctx, "", "-C", destDir, "config", "user.name", "open-software-factory[bot]"); err != nil {
		return "", err
	}
	if _, err := g.runGit(ctx, "", "-C", destDir, "config", "user.email", "open-software-factory[bot]@users.noreply.github.com"); err != nil {
		return "", err
	}

	baseSHA, err := g.runGit(ctx, "", "-C", destDir, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	baseSHA = strings.TrimSpace(baseSHA)

	if _, err := g.runGit(ctx, "", "-C", destDir, "checkout", "-b", branchName); err != nil {
		return "", err
	}
	return baseSHA, nil
}

// CloneOrResumeBranch clones repoURL and resumes branchName from origin when present (fast-forward state
// across retries or review follow-ups), or creates a new branch from baseBranch when absent.
// Protected branches (`main`, `master`, `HEAD`) and branches outside branchPrefix are always rejected.
func (g *GitBroker) CloneOrResumeBranch(
	ctx context.Context,
	repoURL, token, destDir, branchName, baseBranch, branchPrefix string,
) (baseSHA, startSHA string, resumed bool, err error) {
	if branchName == "" || branchName == "main" || branchName == "master" || branchName == "HEAD" {
		return "", "", false, fmt.Errorf("security policy denied: refusing protected or empty branch %q", branchName)
	}
	if branchPrefix != "" && !strings.HasPrefix(branchName, branchPrefix) {
		return "", "", false, fmt.Errorf("security policy denied: branch %q does not have required prefix %q", branchName, branchPrefix)
	}

	cloneArgs := []string{"clone", "--no-tags"}
	if baseBranch != "" {
		cloneArgs = append(cloneArgs, "--branch", baseBranch)
	}
	cloneArgs = append(cloneArgs, repoURL, destDir)

	if _, err := g.runGit(ctx, token, cloneArgs...); err != nil {
		return "", "", false, err
	}
	if _, err := g.runGit(ctx, "", "-C", destDir, "config", "user.name", "open-software-factory[bot]"); err != nil {
		return "", "", false, err
	}
	if _, err := g.runGit(ctx, "", "-C", destDir, "config", "user.email", "open-software-factory[bot]@users.noreply.github.com"); err != nil {
		return "", "", false, err
	}

	baseOut, err := g.runGit(ctx, "", "-C", destDir, "rev-parse", "HEAD")
	if err != nil {
		return "", "", false, err
	}
	baseSHA = strings.TrimSpace(baseOut)

	remoteRef := "refs/heads/" + branchName
	lsOut, err := g.runGit(ctx, token, "-C", destDir, "ls-remote", "--heads", "origin", remoteRef)
	if err != nil {
		return "", "", false, err
	}
	if strings.TrimSpace(lsOut) != "" {
		fetchSpec := remoteRef + ":refs/remotes/origin/" + branchName
		if _, err := g.runGit(ctx, token, "-C", destDir, "fetch", "--no-tags", "origin", fetchSpec); err != nil {
			return "", "", false, err
		}
		if _, err := g.runGit(ctx, "", "-C", destDir, "checkout", "-b", branchName, "refs/remotes/origin/"+branchName); err != nil {
			return "", "", false, err
		}
		headOut, err := g.runGit(ctx, "", "-C", destDir, "rev-parse", "HEAD")
		if err != nil {
			return "", "", false, err
		}
		return baseSHA, strings.TrimSpace(headOut), true, nil
	}

	if _, err := g.runGit(ctx, "", "-C", destDir, "checkout", "-b", branchName); err != nil {
		return "", "", false, err
	}
	return baseSHA, baseSHA, false, nil
}

// ValidateAndPushBranch commits any remaining agent changes, enforces branchPrefix and workflow-file
// protection (rejecting any `.github/workflows/` modifications), and pushes without `--force`.
func (g *GitBroker) ValidateAndPushBranch(
	ctx context.Context,
	repoDir, token, baseRef, branchPrefix, commitMsg string,
) (headSHA string, changedFiles []string, err error) {
	branchOut, err := g.runGit(ctx, "", "-C", repoDir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", nil, err
	}
	branch := strings.TrimSpace(branchOut)
	if branch == "main" || branch == "master" || branch == "HEAD" {
		return "", nil, fmt.Errorf("security policy denied: refusing to push protected branch %q", branch)
	}
	if branchPrefix != "" && !strings.HasPrefix(branch, branchPrefix) {
		return "", nil, fmt.Errorf("security policy denied: branch %q does not have required prefix %q", branch, branchPrefix)
	}

	// Stage and commit uncommitted changes created by the agent, if any.
	statusOut, err := g.runGit(ctx, "", "-C", repoDir, "status", "--porcelain")
	if err != nil {
		return "", nil, err
	}
	if strings.TrimSpace(statusOut) != "" {
		if _, err := g.runGit(ctx, "", "-C", repoDir, "add", "-A"); err != nil {
			return "", nil, err
		}
		if commitMsg == "" {
			commitMsg = "factory: automated change"
		}
		if _, err := g.runGit(ctx, "", "-C", repoDir, "commit", "-m", commitMsg); err != nil {
			return "", nil, err
		}
	}

	diffOut, err := g.runGit(ctx, "", "-C", repoDir, "diff", "--name-only", baseRef+"..HEAD")
	if err != nil {
		return "", nil, err
	}
	for _, line := range strings.Split(strings.TrimSpace(diffOut), "\n") {
		f := strings.TrimSpace(line)
		if f == "" {
			continue
		}
		changedFiles = append(changedFiles, f)
		lower := strings.ToLower(f)
		if strings.HasPrefix(lower, ".github/workflows/") || lower == ".github/workflows" {
			return "", nil, fmt.Errorf("security policy denied: agent modified protected workflow file %q", f)
		}
	}
	if len(changedFiles) == 0 {
		return "", nil, ErrNoChanges
	}

	headOut, err := g.runGit(ctx, "", "-C", repoDir, "rev-parse", "HEAD")
	if err != nil {
		return "", nil, err
	}
	headSHA = strings.TrimSpace(headOut)

	if _, err := g.runGit(ctx, token, "-C", repoDir, "push", "-u", "origin", branch); err != nil {
		return "", nil, err
	}
	return headSHA, changedFiles, nil
}

// CaptureDiff returns a bounded git status + unified diff against baseRef for read-only cross-harness review.
// Output is capped at 64 KiB to stay safely within harness prompt limits.
func (g *GitBroker) CaptureDiff(ctx context.Context, repoDir, baseRef string) (string, error) {
	statusOut, err := g.runGit(ctx, "", "-C", repoDir, "status", "--porcelain")
	if err != nil {
		return "", err
	}

	var diffArgs []string
	if strings.TrimSpace(baseRef) != "" {
		diffArgs = []string{"-C", repoDir, "diff", "--no-color", baseRef}
	} else {
		diffArgs = []string{"-C", repoDir, "diff", "--no-color", "HEAD"}
	}
	diffOut, err := g.runGit(ctx, "", diffArgs...)
	if err != nil {
		return "", err
	}

	const maxBytes = 64 * 1024
	var b strings.Builder
	if strings.TrimSpace(statusOut) != "" {
		b.WriteString("### Git Status\n```text\n")
		b.WriteString(strings.TrimSpace(statusOut))
		b.WriteString("\n```\n\n")
	}
	if strings.TrimSpace(diffOut) != "" {
		b.WriteString("### Unified Diff\n```diff\n")
		if len(diffOut) > maxBytes {
			b.WriteString(diffOut[:maxBytes])
			b.WriteString("\n... [diff truncated at 64 KiB]")
		} else {
			b.WriteString(strings.TrimRight(diffOut, "\n"))
		}
		b.WriteString("\n```\n")
	}
	return b.String(), nil
}
