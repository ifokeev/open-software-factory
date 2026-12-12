package harness

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/open-software-factory/open-software-factory/internal/policy"
	"github.com/open-software-factory/open-software-factory/internal/secrets"
)

// CodexAdapter implements HarnessAdapter for OpenAI's `codex` CLI (`codex exec`).
type CodexAdapter struct {
	Output           io.Writer
	OsfRunBinaryPath string // path to `osf-run` used with `sudo -n -u <AgentUser> <OsfRunBinaryPath> --agent-exec`
}

func (*CodexAdapter) Name() string { return "codex" }

// BuildExecArgs constructs deterministic `codex exec` CLI arguments.
func BuildExecArgs(req RunRequest, summaryFile string) []string {
	args := []string{
		"exec",
		"-C", req.Workdir,
		"-s", req.SandboxMode,
		"--ephemeral",
		"--color", "never",
		"-o", summaryFile,
	}
	if req.Model != "" {
		args = append(args, "-m", req.Model)
	}
	args = append(args, "-")
	return args
}

func (c *CodexAdapter) Run(ctx context.Context, req RunRequest) (*RunResult, error) {
	if req.Command == "" {
		req.Command = "codex"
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

	tmpDir, err := os.MkdirTemp("", "osf-codex-run-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	codexHome := filepath.Join(tmpDir, "codex-home")
	staged, err := StageSkills(req.FactorySkillsDir, req.Workdir, codexHome, req.AgentAuthDir)
	if err != nil {
		return nil, fmt.Errorf("stage skills: %w", err)
	}
	defer staged.Cleanup()

	summaryFile := filepath.Join(tmpDir, "last-message.md")
	args := BuildExecArgs(req, summaryFile)

	if req.DryRun {
		return &RunResult{
			ExitCode:      0,
			Summary:       fmt.Sprintf("[dry-run] would run: %s %s", req.Command, strings.Join(args, " ")),
			StagedSkills:  staged.StagedGlobal,
			SkippedSkills: staged.SkippedLocal,
		}, nil
	}

	extraEnv := make(map[string]string, len(req.Env)+1)
	for k, v := range req.Env {
		extraEnv[k] = v
	}
	extraEnv["CODEX_HOME"] = codexHome
	childEnv := policy.ScrubMasterEnv(os.Environ(), extraEnv)

	runCtx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()

	cmd, cleanupEnv, err := buildPrivilegedOrDirectCmd(runCtx, req.AgentUser, c.OsfRunBinaryPath, tmpDir, req.Command, args, childEnv, req.Prompt)
	if err != nil {
		return nil, err
	}
	defer cleanupEnv()
	cmd.Dir = req.Workdir

	redactor := secrets.NewRedactingWriter(out, req.SecretsByKey)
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

	summaryBytes, _ := os.ReadFile(summaryFile)
	result := &RunResult{
		ExitCode:      exitCode,
		Summary:       strings.TrimSpace(string(summaryBytes)),
		StagedSkills:  staged.StagedGlobal,
		SkippedSkills: staged.SkippedLocal,
		Duration:      dur,
	}
	if runErr != nil {
		return result, fmt.Errorf("codex exited with code %d: %w", exitCode, runErr)
	}
	return result, nil
}
