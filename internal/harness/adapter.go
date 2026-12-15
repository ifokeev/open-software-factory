package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/policy"
	"github.com/ifokeev/open-software-factory/internal/spec"
)

// RunRequest describes one isolated coding-agent execution.
type RunRequest struct {
	Adapter          string
	Command          string
	Model            string
	SandboxMode      string
	Workdir          string
	Prompt           string
	ExtraArgs        []string
	PromptMode       string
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

// AdapterInfo describes a built-in harness adapter's default binary, aliases, and auth behavior.
type AdapterInfo struct {
	Name                 string
	Aliases              []string
	DefaultCommand       string
	AuthCheckCmd         string
	ReauthCmd            string
	SupportsSubscription bool
	Description          string
}

var adapterCatalog = []AdapterInfo{
	{
		Name:                 "codex",
		DefaultCommand:       "codex",
		AuthCheckCmd:         "codex login status",
		ReauthCmd:            "codex login --device-auth",
		SupportsSubscription: true,
		Description:          "OpenAI Codex CLI (`codex exec`, ChatGPT/Plus/Pro subscription or API key)",
	},
	{
		Name:                 "claude-code",
		Aliases:              []string{"claude"},
		DefaultCommand:       "claude",
		SupportsSubscription: true,
		Description:          "Anthropic Claude Code CLI (`claude -p`, Claude Pro/Max subscription or API key)",
	},
	{
		Name:                 "antigravity",
		Aliases:              []string{"agy"},
		DefaultCommand:       "agy",
		SupportsSubscription: true,
		Description:          "Google Antigravity CLI (`agy -p`, Google account subscription)",
	},
	{
		Name:                 "muse",
		Aliases:              []string{"muse-code"},
		DefaultCommand:       "muse",
		SupportsSubscription: true,
		Description:          "Meta Muse Code CLI (`muse exec -p`, Meta account or `META_API_KEY`)",
	},
	{
		Name:                 "deepseek",
		Aliases:              []string{"dsh", "deepseek-harness"},
		DefaultCommand:       "dsh",
		SupportsSubscription: false,
		Description:          "DeepSeek Harness CLI (`dsh --profile headless`, DeepSeek API key / profile)",
	},
	{
		Name:                 "opencode",
		Aliases:              []string{"open-code"},
		DefaultCommand:       "opencode",
		AuthCheckCmd:         "opencode auth list",
		ReauthCmd:            "opencode auth login",
		SupportsSubscription: true,
		Description:          "OpenCode CLI (`opencode run --auto`, multi-provider OAuth subscription or API keys)",
	},
	{
		Name:                 "gemini",
		Aliases:              []string{"gemini-cli"},
		DefaultCommand:       "gemini",
		SupportsSubscription: true,
		Description:          "Google Gemini CLI (`gemini --approval-mode ... -p`, Google OAuth or `GEMINI_API_KEY`)",
	},
	{
		Name:                 "aider",
		DefaultCommand:       "aider",
		SupportsSubscription: false,
		Description:          "Aider AI pair programmer (`aider --yes-always --no-auto-commits --message ...`)",
	},
	{
		Name:                 "goose",
		Aliases:              []string{"goose-cli"},
		DefaultCommand:       "goose",
		SupportsSubscription: false,
		Description:          "Block Goose CLI (`goose run --no-session --text ...`, multi-provider)",
	},
	{
		Name:                 "amp",
		Aliases:              []string{"ampcode"},
		DefaultCommand:       "amp",
		SupportsSubscription: true,
		Description:          "Sourcegraph Amp CLI (`amp -x ...`, Amp subscription or `AMP_API_KEY`)",
	},
	{
		Name:                 "cline",
		Aliases:              []string{"cline-cli"},
		DefaultCommand:       "cline",
		SupportsSubscription: false,
		Description:          "Cline CLI (`cline --auto-approve ...` or `--plan`, multi-provider)",
	},
	{
		Name:                 "cursor",
		Aliases:              []string{"cursor-agent"},
		DefaultCommand:       "agent",
		SupportsSubscription: true,
		Description:          "Cursor Agent CLI (`agent -p --output-format text`, Cursor subscription or API key)",
	},
	{
		Name:                 "copilot",
		Aliases:              []string{"copilot-cli", "github-copilot"},
		DefaultCommand:       "copilot",
		SupportsSubscription: true,
		Description:          "GitHub Copilot CLI (`copilot --allow-all-tools -p`, Copilot subscription)",
	},
	{
		Name:                 "custom",
		Aliases:              []string{"generic"},
		DefaultCommand:       "",
		SupportsSubscription: true,
		Description:          "Generic CLI adapter driven by `command`, `args` templates, and `promptMode` (`stdin` | `arg`)",
	},
}

var adapterInfoByName = func() map[string]AdapterInfo {
	m := make(map[string]AdapterInfo, len(adapterCatalog))
	for _, info := range adapterCatalog {
		m[info.Name] = info
	}
	return m
}()

// Catalog returns metadata for all built-in coding CLI adapters in deterministic display order.
func Catalog() []AdapterInfo {
	out := make([]AdapterInfo, len(adapterCatalog))
	for i, info := range adapterCatalog {
		out[i] = info
		out[i].Aliases = slices.Clone(info.Aliases)
	}
	return out
}

// LookupAdapterInfo resolves canonical or aliased harness names to their AdapterInfo.
func LookupAdapterInfo(name string) (AdapterInfo, bool) {
	canonical, ok := spec.CanonicalHarnessAdapter(name)
	if !ok {
		return AdapterInfo{}, false
	}
	info, exists := adapterInfoByName[canonical]
	return info, exists
}

// NewAdapter constructs the HarnessAdapter for a configured runtime harness name or adapter alias.
func NewAdapter(harnessName string, out io.Writer) (HarnessAdapter, error) {
	canonical, ok := spec.CanonicalHarnessAdapter(harnessName)
	if !ok {
		return nil, fmt.Errorf("unsupported harness %q", harnessName)
	}
	switch canonical {
	case "codex":
		return &CodexAdapter{Output: out}, nil
	case "claude-code":
		return &ClaudeCodeAdapter{Output: out}, nil
	case "custom":
		return &CustomAdapter{Output: out}, nil
	default:
		return newBuiltinCLIAdapter(canonical, out)
	}
}

// prepareChildEnv builds a scrubbed child environment for the untrusted agent, ensuring HOME
// matches agentUser's home directory when privilege-dropping so CLI subscription caches resolve.
func prepareChildEnv(baseEnv []string, reqEnv, extra map[string]string, agentUser string) []string {
	merged := make(map[string]string, len(reqEnv)+len(extra)+1)
	for k, v := range reqEnv {
		merged[k] = v
	}
	for k, v := range extra {
		merged[k] = v
	}
	if agentUser != "" {
		if _, hasHome := merged["HOME"]; !hasHome {
			homeDir := filepath.Join("/home", agentUser)
			if u, err := user.Lookup(agentUser); err == nil && u.HomeDir != "" {
				homeDir = u.HomeDir
			}
			merged["HOME"] = homeDir
		}
	}
	return policy.ScrubMasterEnv(baseEnv, merged)
}

func buildPrivilegedOrDirectCmd(
	ctx context.Context,
	agentUser, osfRunBin, tmpDir, bin string,
	args, childEnv []string,
	stdinText string,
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
	if stdinText != "" {
		cmd.Stdin = strings.NewReader(stdinText)
	}
	return cmd, cleanup, nil
}
