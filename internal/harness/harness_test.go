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

	// Repo-local override in targetRepo/.agents/skills/deploy
	_ = os.MkdirAll(filepath.Join(targetRepo, ".agents", "skills", "deploy"), 0o755)
	_ = os.WriteFile(filepath.Join(targetRepo, ".agents", "skills", "deploy", "SKILL.md"), []byte("repo local deploy"), 0o644)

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
	if !slices.Equal(staged.SkippedLocal, []string{"deploy"}) {
		t.Fatalf("expected deploy skipped for repo-local override, got %v", staged.SkippedLocal)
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
