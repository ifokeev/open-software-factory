package harness

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStageSkillsPrecedenceAndReadOnly(t *testing.T) {
	root := t.TempDir()
	globalSkills := filepath.Join(root, "global-skills")
	targetRepo := filepath.Join(root, "target-repo")
	codexHome := filepath.Join(root, "ephemeral-codex")
	agentAuth := filepath.Join(root, "agent-auth")

	// Global skills: pr-hygiene (not overridden) and deploy (overridden by .agents/skills/deploy).
	_ = os.MkdirAll(filepath.Join(globalSkills, "pr-hygiene", "scripts"), 0o755)
	_ = os.WriteFile(filepath.Join(globalSkills, "pr-hygiene", "SKILL.md"), []byte("global hygiene"), 0o644)
	_ = os.WriteFile(filepath.Join(globalSkills, "pr-hygiene", "scripts", "check.sh"), []byte("#!/bin/sh\necho ok\n"), 0o755)

	_ = os.MkdirAll(filepath.Join(globalSkills, "deploy"), 0o755)
	_ = os.WriteFile(filepath.Join(globalSkills, "deploy", "SKILL.md"), []byte("global deploy"), 0o644)

	for _, rel := range []string{
		".agents/skills/deploy",
		".gemini/skills/gem-skill",
		".opencode/skills/oc-skill",
		".muse/skills/muse-skill",
		".deepseek/skills/ds-skill",
	} {
		_ = os.MkdirAll(filepath.Join(targetRepo, rel), 0o755)
		_ = os.WriteFile(filepath.Join(targetRepo, rel, "SKILL.md"), []byte("repo local"), 0o644)
	}
	for _, slug := range []string{"gem-skill", "oc-skill", "muse-skill", "ds-skill"} {
		_ = os.MkdirAll(filepath.Join(globalSkills, slug), 0o755)
		_ = os.WriteFile(filepath.Join(globalSkills, slug, "SKILL.md"), []byte("global "+slug), 0o644)
	}

	// Persistent subscription auth.json
	_ = os.MkdirAll(agentAuth, 0o755)
	_ = os.WriteFile(filepath.Join(agentAuth, "auth.json"), []byte(`{"token":"sub"}`), 0o600)

	staged, err := StageSkills(globalSkills, targetRepo, codexHome, agentAuth)
	if err != nil {
		t.Fatalf("StageSkills failed: %v", err)
	}
	defer staged.Cleanup()

	if !slices.Equal(staged.StagedGlobal, []string{"pr-hygiene"}) {
		t.Fatalf("expected only pr-hygiene staged, got %v", staged.StagedGlobal)
	}
	if !slices.Equal(staged.SkippedLocal, []string{"deploy", "ds-skill", "gem-skill", "muse-skill", "oc-skill"}) {
		t.Fatalf("expected deploy/ds-skill/gem-skill/muse-skill/oc-skill skipped for repo-local override, got %v", staged.SkippedLocal)
	}

	// Verify global deploy was NOT copied into CODEX_HOME/skills/deploy.
	if _, err := os.Stat(filepath.Join(codexHome, "skills", "deploy")); !os.IsNotExist(err) {
		t.Fatal("overridden global skill should not be staged")
	}

	// Verify auth.json symlinked cleanly.
	linkTarget, err := os.Readlink(filepath.Join(codexHome, "auth.json"))
	if err != nil || linkTarget != filepath.Join(agentAuth, "auth.json") {
		t.Fatalf("unexpected auth.json symlink: %q, err=%v", linkTarget, err)
	}

	// Verify staged SKILL.md is read-only.
	info, err := os.Stat(filepath.Join(codexHome, "skills", "pr-hygiene", "SKILL.md"))
	if err != nil {
		t.Fatalf("stat staged skill: %v", err)
	}
	if info.Mode().Perm()&0o222 != 0 {
		t.Fatalf("expected read-only mode on staged SKILL.md, got %o", info.Mode().Perm())
	}
}

func TestCodexAdapterEndToEndWithMockCLI(t *testing.T) {
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "ops_must_be_stripped")

	root := t.TempDir()
	workdir := filepath.Join(root, "repo")
	_ = os.MkdirAll(workdir, 0o755)

	secretVal := "super-secret-db-password"
	mockCodex := filepath.Join(root, "codex")
	script := `#!/bin/sh
set -eu
summary=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) summary="$2"; shift 2 ;;
    *) shift ;;
  esac
done
prompt=$(cat)
echo "PROMPT=$prompt"
echo "OP=${OP_SERVICE_ACCOUNT_TOKEN:-}"
echo "DB=$DB_PASS"
echo "CODEX_HOME_EXISTS=$(test -d "$CODEX_HOME/skills" && echo yes || echo no)"
if [ -n "$summary" ]; then
  echo "summary ok" > "$summary"
fi
`
	if err := os.WriteFile(mockCodex, []byte(script), 0o755); err != nil {
		t.Fatalf("write mock codex: %v", err)
	}

	var out bytes.Buffer
	adapter := &CodexAdapter{Output: &out}
	res, err := adapter.Run(context.Background(), RunRequest{
		Command:      mockCodex,
		SandboxMode:  "workspace-write",
		Workdir:      workdir,
		Prompt:       "Fix bug #42",
		Timeout:      10 * time.Second,
		Env:          map[string]string{"DB_PASS": secretVal},
		SecretsByKey: map[string]string{"DB_PASS": secretVal},
	})
	if err != nil {
		t.Fatalf("CodexAdapter.Run failed: %v\noutput:\n%s", err, out.String())
	}
	if res.ExitCode != 0 || res.Summary != "summary ok" {
		t.Fatalf("unexpected RunResult: %+v", res)
	}

	logged := out.String()
	if !strings.Contains(logged, "PROMPT=Fix bug #42") {
		t.Fatalf("prompt missing in output: %s", logged)
	}
	if !strings.Contains(logged, "OP=\n") {
		t.Fatalf("OP_SERVICE_ACCOUNT_TOKEN was not stripped: %s", logged)
	}
	if strings.Contains(logged, secretVal) || !strings.Contains(logged, "DB=[REDACTED:DB_PASS]") {
		t.Fatalf("secret was not redacted in output: %s", logged)
	}
	if !strings.Contains(logged, "CODEX_HOME_EXISTS=yes") {
		t.Fatalf("CODEX_HOME skills dir missing: %s", logged)
	}
}

func TestClaudeCodeAdapterEndToEndWithMockCLI(t *testing.T) {
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "ops_must_be_stripped")
	t.Setenv("BWS_ACCESS_TOKEN", "bws_must_be_stripped")
	t.Setenv("VAULT_TOKEN", "hvs_must_be_stripped")

	root := t.TempDir()
	workdir := filepath.Join(root, "repo")
	globalSkills := filepath.Join(root, "global-skills")
	_ = os.MkdirAll(workdir, 0o755)
	_ = os.MkdirAll(filepath.Join(globalSkills, "pr-hygiene"), 0o755)
	_ = os.WriteFile(filepath.Join(globalSkills, "pr-hygiene", "SKILL.md"), []byte("---\nname: pr-hygiene\ndescription: d\n---\nbody\n"), 0o644)

	secretVal := "claude-db-secret-99"
	mockClaude := filepath.Join(root, "claude")
	script := `#!/bin/sh
set -eu
perm=""
add_dir=""
while [ $# -gt 0 ]; do
  case "$1" in
    --permission-mode) perm="$2"; shift 2 ;;
    --add-dir) add_dir="$2"; shift 2 ;;
    *) shift ;;
  esac
done
prompt=$(cat)
echo "PERM=$perm"
echo "ADD_DIR_EXISTS=$(test -d "$add_dir" && echo yes || echo no)"
echo "OP=${OP_SERVICE_ACCOUNT_TOKEN:-}"
echo "BWS=${BWS_ACCESS_TOKEN:-}"
echo "VAULT=${VAULT_TOKEN:-}"
echo "DB=$DB_PASS"
echo "PROMPT=$prompt"
`
	if err := os.WriteFile(mockClaude, []byte(script), 0o755); err != nil {
		t.Fatalf("write mock claude: %v", err)
	}

	var out bytes.Buffer
	adapter, err := NewAdapter("claude-code", &out)
	if err != nil {
		t.Fatalf("NewAdapter(claude-code): %v", err)
	}
	res, err := adapter.Run(context.Background(), RunRequest{
		Command:          mockClaude,
		SandboxMode:      "workspace-write",
		Workdir:          workdir,
		FactorySkillsDir: globalSkills,
		Prompt:           "Fix bug #77",
		Timeout:          10 * time.Second,
		Env:              map[string]string{"DB_PASS": secretVal},
		SecretsByKey:     map[string]string{"DB_PASS": secretVal},
	})
	if err != nil {
		t.Fatalf("ClaudeCodeAdapter.Run failed: %v\noutput:\n%s", err, out.String())
	}
	logged := out.String()
	if !strings.Contains(logged, "PERM=acceptEdits") {
		t.Fatalf("expected acceptEdits permission mode, got:\n%s", logged)
	}
	if !strings.Contains(logged, "ADD_DIR_EXISTS=yes") {
		t.Fatalf("expected staged skills add-dir, got:\n%s", logged)
	}
	if !strings.Contains(logged, "OP=\nBWS=\nVAULT=\n") {
		t.Fatalf("master tokens leaked into claude env:\n%s", logged)
	}
	if strings.Contains(logged, secretVal) || !strings.Contains(logged, "DB=[REDACTED:DB_PASS]") {
		t.Fatalf("secret not redacted in claude output:\n%s", logged)
	}
	if !strings.Contains(res.Summary, "PERM=acceptEdits") {
		t.Fatalf("expected redacted summary populated, got: %q", res.Summary)
	}
}

func TestAllBuiltinAdaptersArgsDryRunAndExec(t *testing.T) {
	cases := []struct {
		name           string
		canonical      string
		model          string
		sandboxMode    string
		extraArgs      []string
		wantDrySubstrs []string
	}{
		{
			name:           "antigravity",
			canonical:      "antigravity",
			model:          "gemini-3.1-pro",
			sandboxMode:    "workspace-write",
			extraArgs:      []string{"--effort", "high"},
			wantDrySubstrs: []string{"agy", "-p", "<prompt>", "--mode", "accept-edits", "--sandbox", "--model", "gemini-3.1-pro", "--effort", "high"},
		},
		{
			name:           "agy",
			canonical:      "antigravity",
			sandboxMode:    "danger-full-access",
			wantDrySubstrs: []string{"agy", "--dangerously-skip-permissions"},
		},
		{
			name:           "muse",
			canonical:      "muse",
			model:          "muse-spark-1.2",
			sandboxMode:    "danger-full-access",
			wantDrySubstrs: []string{"muse", "exec", "-p", "--yolo", "--model", "muse-spark-1.2", "<prompt>"},
		},
		{
			name:           "deepseek",
			canonical:      "deepseek",
			model:          "deepseek-coder",
			sandboxMode:    "workspace-write",
			wantDrySubstrs: []string{"dsh", "--profile", "headless", "--model", "deepseek-coder", "-"},
		},
		{
			name:           "opencode",
			canonical:      "opencode",
			model:          "deepseek/deepseek-reasoner",
			sandboxMode:    "workspace-write",
			wantDrySubstrs: []string{"opencode", "run", "--auto", "--model", "deepseek/deepseek-reasoner", "<prompt>"},
		},
		{
			name:           "gemini",
			canonical:      "gemini",
			sandboxMode:    "read-only",
			wantDrySubstrs: []string{"gemini", "--approval-mode", "plan", "--output-format", "text", "-p", "<prompt>"},
		},
		{
			name:           "aider",
			canonical:      "aider",
			sandboxMode:    "read-only",
			wantDrySubstrs: []string{"aider", "--yes-always", "--no-auto-commits", "--dry-run", "--message", "<prompt>"},
		},
		{
			name:           "goose",
			canonical:      "goose",
			sandboxMode:    "workspace-write",
			wantDrySubstrs: []string{"goose", "run", "--no-session", "--text", "<prompt>"},
		},
		{
			name:           "amp",
			canonical:      "amp",
			sandboxMode:    "danger-full-access",
			wantDrySubstrs: []string{"amp", "--dangerously-allow-all", "-x", "<prompt>"},
		},
		{
			name:           "cline",
			canonical:      "cline",
			sandboxMode:    "read-only",
			wantDrySubstrs: []string{"cline", "--plan", "<prompt>"},
		},
		{
			name:           "cursor",
			canonical:      "cursor",
			sandboxMode:    "danger-full-access",
			wantDrySubstrs: []string{"agent", "-p", "--output-format", "text", "--force", "<prompt>"},
		},
		{
			name:           "copilot",
			canonical:      "copilot",
			sandboxMode:    "workspace-write",
			wantDrySubstrs: []string{"copilot", "--allow-all-tools", "-p", "<prompt>"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "ops_must_be_scrubbed")

			root := t.TempDir()
			workdir := filepath.Join(root, "repo")
			globalSkills := filepath.Join(root, "skills")
			_ = os.MkdirAll(workdir, 0o755)
			_ = os.MkdirAll(filepath.Join(globalSkills, "pr-hygiene"), 0o755)
			_ = os.WriteFile(filepath.Join(globalSkills, "pr-hygiene", "SKILL.md"), []byte("---\nname: pr-hygiene\ndescription: d\n---\nbody\n"), 0o644)

			var out bytes.Buffer
			adapter, err := NewAdapter(tc.name, &out)
			if err != nil {
				t.Fatalf("NewAdapter(%q): %v", tc.name, err)
			}
			if adapter.Name() != tc.canonical {
				t.Fatalf("adapter.Name() = %q, want %q", adapter.Name(), tc.canonical)
			}

			dryRes, err := adapter.Run(context.Background(), RunRequest{
				Model:            tc.model,
				SandboxMode:      tc.sandboxMode,
				Workdir:          workdir,
				FactorySkillsDir: globalSkills,
				Prompt:           "Fix bug #12",
				ExtraArgs:        tc.extraArgs,
				DryRun:           true,
			})
			if err != nil {
				t.Fatalf("dry-run failed: %v", err)
			}
			for _, sub := range tc.wantDrySubstrs {
				if !strings.Contains(dryRes.Summary, sub) {
					t.Fatalf("dry-run summary missing %q: %s", sub, dryRes.Summary)
				}
			}

			secretVal := "secret-token-" + tc.canonical
			mockBin := filepath.Join(root, tc.canonical)
			mockScript := `#!/bin/sh
set -eu
stdin_data=""
if [ ! -t 0 ]; then
  stdin_data=$(cat || true)
fi
echo "ARGS=$*"
echo "STDIN=$stdin_data"
echo "OP=${OP_SERVICE_ACCOUNT_TOKEN:-}"
echo "SKILLS_EXISTS=$(test -d "$OSF_SKILLS_DIR/pr-hygiene" && echo yes || echo no)"
echo "SECRET=$TEST_SECRET"
`
			if err := os.WriteFile(mockBin, []byte(mockScript), 0o755); err != nil {
				t.Fatalf("write mock CLI: %v", err)
			}

			execRes, err := adapter.Run(context.Background(), RunRequest{
				Command:          mockBin,
				Model:            tc.model,
				SandboxMode:      tc.sandboxMode,
				Workdir:          workdir,
				FactorySkillsDir: globalSkills,
				Prompt:           "Fix bug #12",
				ExtraArgs:        tc.extraArgs,
				Timeout:          10 * time.Second,
				Env:              map[string]string{"TEST_SECRET": secretVal},
				SecretsByKey:     map[string]string{"TEST_SECRET": secretVal},
			})
			if err != nil {
				t.Fatalf("mock exec failed: %v\noutput:\n%s", err, out.String())
			}
			logged := out.String()
			if !strings.Contains(logged, "Fix bug #12") {
				t.Fatalf("expected prompt delivered to %s, got:\n%s", tc.name, logged)
			}
			if !strings.Contains(logged, "OP=\n") {
				t.Fatalf("expected master env scrubbed, got:\n%s", logged)
			}
			if !strings.Contains(logged, "SKILLS_EXISTS=yes") {
				t.Fatalf("expected OSF_SKILLS_DIR populated, got:\n%s", logged)
			}
			if strings.Contains(logged, secretVal) || !strings.Contains(logged, "SECRET=[REDACTED:TEST_SECRET]") {
				t.Fatalf("expected secret redacted, got:\n%s", logged)
			}
			if execRes.ExitCode != 0 {
				t.Fatalf("expected exit 0, got %d", execRes.ExitCode)
			}
		})
	}
}

func TestCustomAdapterAndPrepareChildEnv(t *testing.T) {
	root := t.TempDir()
	workdir := filepath.Join(root, "repo")
	_ = os.MkdirAll(workdir, 0o755)

	mockCustom := filepath.Join(root, "my-cli")
	script := `#!/bin/sh
set -eu
summary=""
while [ $# -gt 0 ]; do
  case "$1" in
    --out) summary="$2"; shift 2 ;;
    *) printf 'ARG=%s\n' "$1"; shift ;;
  esac
done
if [ -n "$summary" ]; then
  echo "custom summary file output" > "$summary"
fi
`
	if err := os.WriteFile(mockCustom, []byte(script), 0o755); err != nil {
		t.Fatalf("write mock custom cli: %v", err)
	}

	var out bytes.Buffer
	adapter, err := NewAdapter("custom", &out)
	if err != nil {
		t.Fatalf("NewAdapter(custom): %v", err)
	}
	res, err := adapter.Run(context.Background(), RunRequest{
		Command:     mockCustom,
		Model:       "custom-model-v1",
		SandboxMode: "workspace-write",
		Workdir:     workdir,
		Prompt:      "Ship test coverage",
		ExtraArgs:   []string{"run", "--cwd", "{{workdir}}", "--model", "{{model}}", "--out", "{{summaryFile}}", "--prompt", "{{prompt}}"},
		Timeout:     10 * time.Second,
	})
	if err != nil {
		t.Fatalf("CustomAdapter.Run failed: %v", err)
	}
	if res.Summary != "custom summary file output" {
		t.Fatalf("expected summary from {{summaryFile}}, got %q", res.Summary)
	}
	logged := out.String()
	for _, want := range []string{"ARG=custom-model-v1", "ARG=" + workdir, "ARG=Ship test coverage"} {
		if !strings.Contains(logged, want) {
			t.Fatalf("missing expanded arg %q in output:\n%s", want, logged)
		}
	}

	// Verify promptMode: arg appends prompt when {{prompt}} is absent from ExtraArgs.
	args, stdinPrompt, _ := BuildCustomArgs(RunRequest{
		PromptMode: "arg",
		ExtraArgs:  []string{"--fast"},
	}, "/tmp/skills", "/tmp/sum.md", "Do thing")
	if stdinPrompt != "" || !slices.Equal(args, []string{"--fast", "Do thing"}) {
		t.Fatalf("unexpected BuildCustomArgs(arg): args=%v stdin=%q", args, stdinPrompt)
	}

	// Verify prepareChildEnv sets HOME for privilege-dropped AgentUser and scrubs OP_*.
	childEnv := prepareChildEnv([]string{"HOME=/home/osf-broker", "OP_SERVICE_ACCOUNT_TOKEN=secret"}, nil, nil, "osf-agent")
	if !slices.Contains(childEnv, "HOME=/home/osf-agent") {
		t.Fatalf("expected HOME=/home/osf-agent in childEnv, got %v", childEnv)
	}
	for _, kv := range childEnv {
		if strings.HasPrefix(kv, "OP_") {
			t.Fatalf("master env leaked: %s", kv)
		}
	}
}

func TestRunShellCheck_ScrubsAndRedacts(t *testing.T) {
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "ops_master_secret_must_never_leak")
	workdir := t.TempDir()

	var out bytes.Buffer
	res, err := RunShellCheck(context.Background(), ShellCheckRequest{
		Name:         "env-leak-check",
		Command:      `printf "OP=%s PROJ=%s\n" "${OP_SERVICE_ACCOUNT_TOKEN:-none}" "${DB_TOKEN:-unset}"`,
		Workdir:      workdir,
		Timeout:      5 * time.Second,
		Env:          map[string]string{"DB_TOKEN": "proj_secret_123456"},
		SecretsByKey: map[string]string{"DB_TOKEN": "proj_secret_123456"},
		Output:       &out,
	})
	if err != nil {
		t.Fatalf("RunShellCheck error: %v", err)
	}
	if !res.Passed || res.ExitCode != 0 {
		t.Fatalf("expected check to pass, got %+v", res)
	}
	for _, text := range []string{out.String(), res.OutputSnippet} {
		if strings.Contains(text, "ops_master_secret_must_never_leak") {
			t.Fatalf("master OP token leaked into check output: %q", text)
		}
		if strings.Contains(text, "proj_secret_123456") {
			t.Fatalf("project secret leaked unredacted: %q", text)
		}
		if !strings.Contains(text, "OP=none") || !strings.Contains(text, "[REDACTED:DB_TOKEN]") {
			t.Fatalf("expected OP=none and [REDACTED:DB_TOKEN], got %q", text)
		}
	}

	failRes, err := RunShellCheck(context.Background(), ShellCheckRequest{
		Name:    "failing-check",
		Command: "echo boom && exit 3",
		Workdir: workdir,
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("RunShellCheck failing command unexpected error: %v", err)
	}
	if failRes.Passed || failRes.ExitCode != 3 {
		t.Fatalf("expected exit 3 failure, got %+v", failRes)
	}
}
