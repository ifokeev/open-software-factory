package harness

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/secrets"
)

// ClaudeCodeAdapter implements HarnessAdapter for Anthropic's `claude` CLI (`claude -p`).
type ClaudeCodeAdapter struct {
	Output           io.Writer
	OsfRunBinaryPath string
}

func (*ClaudeCodeAdapter) Name() string { return "claude-code" }

// MapClaudePermissionMode translates OSF sandboxMode into `claude --permission-mode`.
func MapClaudePermissionMode(sandboxMode string) string {
	switch sandboxMode {
	case "read-only":
		return "plan"
	case "danger-full-access":
		return "bypassPermissions"
	default:
		return "acceptEdits"
	}
}

// BuildClaudeExecArgs constructs deterministic non-interactive `claude -p` CLI arguments.
func BuildClaudeExecArgs(req RunRequest, stagedSkillsDir string) []string {
	args := []string{
		"-p",
		"--output-format", "text",
		"--no-session-persistence",
		"--permission-mode", MapClaudePermissionMode(req.SandboxMode),
	}
	if stagedSkillsDir != "" {
		args = append(args, "--add-dir", stagedSkillsDir)
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	args = append(args, req.ExtraArgs...)
	return args
}

func (c *ClaudeCodeAdapter) Run(ctx context.Context, req RunRequest) (*RunResult, error) {
	if req.Command == "" {
		req.Command = "claude"
	}
	if req.SandboxMode == "" {
		req.SandboxMode = "workspace-write"
	}
	if req.Timeout <= 0 {
		req.Timeout = 30 * time.Minute
	}

	out := c.Output
	if out == nil {
		out = os.Stdout
	}

	tmpDir, err := os.MkdirTemp("", "osf-claude-run-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	stageRoot := filepath.Join(tmpDir, "claude-home")
	staged, err := StageSkills(req.FactorySkillsDir, req.Workdir, stageRoot, "")
	if err != nil {
		return nil, fmt.Errorf("stage skills: %w", err)
	}
	defer staged.Cleanup()

	skillsDir := filepath.Join(stageRoot, "skills")
	args := BuildClaudeExecArgs(req, skillsDir)

	prompt := req.Prompt
	if len(staged.StagedGlobal) > 0 {
		prompt = fmt.Sprintf("%s\n\nGlobal factory skills are available read-only under %s (%s).",
			prompt, skillsDir, strings.Join(staged.StagedGlobal, ", "))
	}

	if req.DryRun {
		return &RunResult{
			ExitCode:      0,
			Summary:       fmt.Sprintf("[dry-run] would run: %s %s", req.Command, strings.Join(args, " ")),
			StagedSkills:  staged.StagedGlobal,
			SkippedSkills: staged.SkippedLocal,
		}, nil
	}

	childEnv := prepareChildEnv(os.Environ(), req.Env, map[string]string{
		"OSF_SKILLS_DIR": skillsDir,
	}, req.AgentUser)
	runCtx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()

	cmd, cleanupEnv, err := buildPrivilegedOrDirectCmd(runCtx, req.AgentUser, c.OsfRunBinaryPath, tmpDir, req.Command, args, childEnv, prompt)
	if err != nil {
		return nil, err
	}
	defer cleanupEnv()
	cmd.Dir = req.Workdir

	var capturedSummary bytes.Buffer
	tee := io.MultiWriter(out, &capturedSummary)
	redactor := secrets.NewRedactingWriter(tee, req.SecretsByKey)
	cmd.Stdout = redactor
	cmd.Stderr = redactor

	start := time.Now()
	runErr := cmd.Run()
	_ = redactor.Close()
	dur := time.Since(start)

	exitCode := 0
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = 1
		}
	}

	result := &RunResult{
		ExitCode:      exitCode,
		Summary:       strings.TrimSpace(capturedSummary.String()),
		StagedSkills:  staged.StagedGlobal,
		SkippedSkills: staged.SkippedLocal,
		Duration:      dur,
	}
	if runErr != nil {
		return result, fmt.Errorf("claude exited with code %d: %w", exitCode, runErr)
	}
	return result, nil
}
