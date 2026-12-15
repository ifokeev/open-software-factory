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

type argBuilder func(req RunRequest, skillsDir, prompt string) (args []string, stdinPrompt string)

type builtinSpec struct {
	name           string
	defaultCommand string
	buildArgs      argBuilder
}

// CLIAdapter implements HarnessAdapter for standard non-interactive coding CLIs.
type CLIAdapter struct {
	spec             builtinSpec
	Output           io.Writer
	OsfRunBinaryPath string
}

func (a *CLIAdapter) Name() string { return a.spec.name }

var builtinAdapterSpecs = map[string]builtinSpec{
	"antigravity": {
		name:           "antigravity",
		defaultCommand: "agy",
		buildArgs: func(req RunRequest, skillsDir, prompt string) ([]string, string) {
			args := []string{"-p", prompt, "--output-format", "text"}
			switch req.SandboxMode {
			case "read-only":
				args = append(args, "--mode", "plan")
			case "danger-full-access":
				args = append(args, "--dangerously-skip-permissions")
			default:
				args = append(args, "--mode", "accept-edits", "--sandbox")
			}
			if skillsDir != "" {
				args = append(args, "--add-dir", skillsDir)
			}
			if req.Model != "" {
				args = append(args, "--model", req.Model)
			}
			args = append(args, req.ExtraArgs...)
			return args, ""
		},
	},
	"muse": {
		name:           "muse",
		defaultCommand: "muse",
		buildArgs: func(req RunRequest, _ string, prompt string) ([]string, string) {
			args := []string{"exec", "-p"}
			if req.SandboxMode == "danger-full-access" {
				args = append(args, "--yolo")
			}
			if req.Model != "" {
				args = append(args, "--model", req.Model)
			}
			args = append(args, req.ExtraArgs...)
			args = append(args, prompt)
			return args, ""
		},
	},
	"deepseek": {
		name:           "deepseek",
		defaultCommand: "dsh",
		buildArgs: func(req RunRequest, _ string, prompt string) ([]string, string) {
			args := []string{"--profile", "headless"}
			if req.Model != "" {
				args = append(args, "--model", req.Model)
			}
			args = append(args, req.ExtraArgs...)
			args = append(args, "-")
			return args, prompt
		},
	},
	"opencode": {
		name:           "opencode",
		defaultCommand: "opencode",
		buildArgs: func(req RunRequest, _ string, prompt string) ([]string, string) {
			args := []string{"run"}
			if req.SandboxMode != "read-only" {
				args = append(args, "--auto")
			}
			if req.Model != "" {
				args = append(args, "--model", req.Model)
			}
			args = append(args, req.ExtraArgs...)
			args = append(args, prompt)
			return args, ""
		},
	},
	"gemini": {
		name:           "gemini",
		defaultCommand: "gemini",
		buildArgs: func(req RunRequest, _ string, prompt string) ([]string, string) {
			approvalMode := "auto_edit"
			switch req.SandboxMode {
			case "read-only":
				approvalMode = "plan"
			case "danger-full-access":
				approvalMode = "yolo"
			}
			args := []string{"--approval-mode", approvalMode, "--output-format", "text"}
			if req.Model != "" {
				args = append(args, "--model", req.Model)
			}
			args = append(args, req.ExtraArgs...)
			args = append(args, "-p", prompt)
			return args, ""
		},
	},
	"aider": {
		name:           "aider",
		defaultCommand: "aider",
		buildArgs: func(req RunRequest, _ string, prompt string) ([]string, string) {
			args := []string{"--yes-always", "--no-auto-commits", "--no-stream"}
			if req.SandboxMode == "read-only" {
				args = append(args, "--dry-run")
			}
			if req.Model != "" {
				args = append(args, "--model", req.Model)
			}
			args = append(args, req.ExtraArgs...)
			args = append(args, "--message", prompt)
			return args, ""
		},
	},
	"goose": {
		name:           "goose",
		defaultCommand: "goose",
		buildArgs: func(req RunRequest, _ string, prompt string) ([]string, string) {
			args := []string{"run", "--no-session", "--output-format", "text"}
			if req.Model != "" {
				args = append(args, "--model", req.Model)
			}
			args = append(args, req.ExtraArgs...)
			args = append(args, "--text", prompt)
			return args, ""
		},
	},
	"amp": {
		name:           "amp",
		defaultCommand: "amp",
		buildArgs: func(req RunRequest, _ string, prompt string) ([]string, string) {
			var args []string
			if req.SandboxMode == "danger-full-access" {
				args = append(args, "--dangerously-allow-all")
			}
			args = append(args, req.ExtraArgs...)
			args = append(args, "-x", prompt)
			return args, ""
		},
	},
	"cline": {
		name:           "cline",
		defaultCommand: "cline",
		buildArgs: func(req RunRequest, _ string, prompt string) ([]string, string) {
			var args []string
			if req.SandboxMode == "read-only" {
				args = append(args, "--plan")
			} else {
				args = append(args, "--auto-approve")
			}
			if req.Model != "" {
				args = append(args, "--model", req.Model)
			}
			args = append(args, req.ExtraArgs...)
			args = append(args, prompt)
			return args, ""
		},
	},
	"cursor": {
		name:           "cursor",
		defaultCommand: "agent",
		buildArgs: func(req RunRequest, _ string, prompt string) ([]string, string) {
			args := []string{"-p", "--output-format", "text"}
			switch req.SandboxMode {
			case "read-only":
				args = append(args, "--mode", "plan")
			case "danger-full-access":
				args = append(args, "--force")
			}
			if req.Model != "" {
				args = append(args, "--model", req.Model)
			}
			args = append(args, req.ExtraArgs...)
			args = append(args, prompt)
			return args, ""
		},
	},
	"copilot": {
		name:           "copilot",
		defaultCommand: "copilot",
		buildArgs: func(req RunRequest, _ string, prompt string) ([]string, string) {
			var args []string
			if req.SandboxMode != "read-only" {
				args = append(args, "--allow-all-tools")
			}
			if req.Model != "" {
				args = append(args, "--model", req.Model)
			}
			args = append(args, req.ExtraArgs...)
			args = append(args, "-p", prompt)
			return args, ""
		},
	},
}

func newBuiltinCLIAdapter(canonicalName string, out io.Writer) (*CLIAdapter, error) {
	specDef, ok := builtinAdapterSpecs[canonicalName]
	if !ok {
		return nil, fmt.Errorf("unsupported built-in harness %q", canonicalName)
	}
	return &CLIAdapter{
		spec:   specDef,
		Output: out,
	}, nil
}

func (a *CLIAdapter) Run(ctx context.Context, req RunRequest) (*RunResult, error) {
	if req.Command == "" {
		req.Command = a.spec.defaultCommand
	}
	return runStandardCLI(ctx, a.spec.name, a.Output, a.OsfRunBinaryPath, req, false, a.spec.buildArgs)
}

// CustomAdapter executes any user-specified coding CLI using argv templates (`Args`) and `PromptMode` (`stdin` | `arg`).
type CustomAdapter struct {
	Output           io.Writer
	OsfRunBinaryPath string
}

func (*CustomAdapter) Name() string { return "custom" }

func (c *CustomAdapter) Run(ctx context.Context, req RunRequest) (*RunResult, error) {
	if strings.TrimSpace(req.Command) == "" {
		return nil, fmt.Errorf("custom harness requires a non-empty command")
	}
	return runStandardCLI(ctx, "custom", c.Output, c.OsfRunBinaryPath, req, true, nil)
}

// BuildCustomArgs expands placeholder tokens in req.ExtraArgs safely without shell interpolation.
func BuildCustomArgs(req RunRequest, skillsDir, summaryFile, prompt string) (args []string, stdinPrompt string, usedSummaryFile bool) {
	hasPromptToken := false
	repl := strings.NewReplacer(
		"{{prompt}}", prompt,
		"{{workdir}}", req.Workdir,
		"{{model}}", req.Model,
		"{{skillsDir}}", skillsDir,
		"{{sandboxMode}}", req.SandboxMode,
		"{{summaryFile}}", summaryFile,
	)

	args = make([]string, 0, len(req.ExtraArgs)+1)
	for _, rawArg := range req.ExtraArgs {
		if strings.Contains(rawArg, "{{prompt}}") {
			hasPromptToken = true
		}
		if strings.Contains(rawArg, "{{summaryFile}}") {
			usedSummaryFile = true
		}
		args = append(args, repl.Replace(rawArg))
	}

	if !hasPromptToken {
		if strings.EqualFold(strings.TrimSpace(req.PromptMode), "arg") {
			args = append(args, prompt)
		} else {
			stdinPrompt = prompt
		}
	}
	return args, stdinPrompt, usedSummaryFile
}

func runStandardCLI(
	ctx context.Context,
	adapterName string,
	out io.Writer,
	osfRunBin string,
	req RunRequest,
	isCustom bool,
	builder argBuilder,
) (*RunResult, error) {
	if req.SandboxMode == "" {
		req.SandboxMode = "workspace-write"
	}
	if req.Timeout <= 0 {
		req.Timeout = 30 * time.Minute
	}
	if out == nil {
		out = os.Stdout
	}

	tmpDir, err := os.MkdirTemp("", fmt.Sprintf("osf-%s-run-*", adapterName))
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	stageRoot := filepath.Join(tmpDir, "harness-home")
	staged, err := StageSkills(req.FactorySkillsDir, req.Workdir, stageRoot, "")
	if err != nil {
		return nil, fmt.Errorf("stage skills: %w", err)
	}
	defer staged.Cleanup()

	skillsDir := filepath.Join(stageRoot, "skills")
	prompt := req.Prompt
	if len(staged.StagedGlobal) > 0 {
		prompt = fmt.Sprintf("%s\n\nGlobal factory skills are available read-only under %s (%s).",
			prompt, skillsDir, strings.Join(staged.StagedGlobal, ", "))
	}

	summaryFile := filepath.Join(tmpDir, "last-message.md")
	var args []string
	var stdinPrompt string
	var checkSummaryFile bool
	if isCustom {
		args, stdinPrompt, checkSummaryFile = BuildCustomArgs(req, skillsDir, summaryFile, prompt)
	} else {
		args, stdinPrompt = builder(req, skillsDir, prompt)
	}

	if req.DryRun {
		previewArgs := make([]string, len(args))
		for i, arg := range args {
			if prompt != "" && arg == prompt {
				previewArgs[i] = "<prompt>"
			} else if prompt != "" && strings.Contains(arg, prompt) {
				previewArgs[i] = strings.ReplaceAll(arg, prompt, "<prompt>")
			} else {
				previewArgs[i] = arg
			}
		}
		return &RunResult{
			ExitCode:      0,
			Summary:       fmt.Sprintf("[dry-run] would run: %s %s", req.Command, strings.Join(previewArgs, " ")),
			StagedSkills:  staged.StagedGlobal,
			SkippedSkills: staged.SkippedLocal,
		}, nil
	}

	childEnv := prepareChildEnv(os.Environ(), req.Env, map[string]string{
		"OSF_SKILLS_DIR": skillsDir,
	}, req.AgentUser)

	runCtx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()

	cmd, cleanupEnv, err := buildPrivilegedOrDirectCmd(runCtx, req.AgentUser, osfRunBin, tmpDir, req.Command, args, childEnv, stdinPrompt)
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

	summaryText := strings.TrimSpace(capturedSummary.String())
	if checkSummaryFile {
		if rawSummary, readErr := os.ReadFile(summaryFile); readErr == nil && strings.TrimSpace(string(rawSummary)) != "" {
			summaryText = strings.TrimSpace(string(rawSummary))
		}
	}

	result := &RunResult{
		ExitCode:      exitCode,
		Summary:       summaryText,
		StagedSkills:  staged.StagedGlobal,
		SkippedSkills: staged.SkippedLocal,
		Duration:      dur,
	}
	if runErr != nil {
		return result, fmt.Errorf("%s exited with code %d: %w", adapterName, exitCode, runErr)
	}
	return result, nil
}
