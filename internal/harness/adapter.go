package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// RunRequest describes one isolated coding-agent execution.
type RunRequest struct {
	Command          string
	Model            string
	SandboxMode      string
	Workdir          string
	Prompt           string
	Timeout          time.Duration
	Env              map[string]string
	SecretsByKey     map[string]string
	FactorySkillsDir string
	AgentAuthDir     string
	AgentUser        string
	DryRun           bool
}

// RunResult summarizes a completed harness execution.
type RunResult struct {
	ExitCode      int
	Summary       string
	StagedSkills  []string
	SkippedSkills []string
	Duration      time.Duration
}

// HarnessAdapter executes a coding CLI inside an isolated workspace and staged skills dir.
type HarnessAdapter interface {
	Name() string
	Run(ctx context.Context, req RunRequest) (*RunResult, error)
}

// NewAdapter constructs the HarnessAdapter for a configured runtime harness name.
func NewAdapter(harnessName string, out io.Writer) (HarnessAdapter, error) {
	switch harnessName {
	case "", "codex":
		return &CodexAdapter{Output: out}, nil
	case "claude-code", "claude":
		return &ClaudeCodeAdapter{Output: out}, nil
	default:
		return nil, fmt.Errorf("unsupported harness %q", harnessName)
	}
}

func buildPrivilegedOrDirectCmd(
	ctx context.Context,
	agentUser, osfRunBin, tmpDir, bin string,
	args, childEnv []string,
	prompt string,
) (cmd *exec.Cmd, cleanup func(), err error) {
	cleanup = func() {}
	if agentUser != "" {
		if osfRunBin == "" {
			osfRunBin = "/usr/local/bin/osf-run"
		}
		envFile := filepath.Join(tmpDir, "agent-env.json")
		envJSON, err := json.Marshal(childEnv)
		if err != nil {
			return nil, cleanup, fmt.Errorf("marshal child env: %w", err)
		}
		if err := os.WriteFile(envFile, envJSON, 0o640); err != nil {
			return nil, cleanup, fmt.Errorf("write agent env file: %w", err)
		}
		_ = os.Chmod(tmpDir, 0o755)
		cleanup = func() { _ = os.Remove(envFile) }

		sudoArgs := []string{"-n", "-u", agentUser, osfRunBin, "--agent-exec", "--env-file", envFile, "--", bin}
		sudoArgs = append(sudoArgs, args...)
		cmd = exec.CommandContext(ctx, "sudo", sudoArgs...)
	} else {
		cmd = exec.CommandContext(ctx, bin, args...)
		cmd.Env = childEnv
	}
	cmd.Stdin = strings.NewReader(prompt)
	return cmd, cleanup, nil
}
