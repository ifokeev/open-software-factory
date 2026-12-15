package bootstrap

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ifokeev/open-software-factory/internal/spec"
)

type mockTransport struct {
	written map[string]string
	scripts []string
	replies map[string]string
}

func (m *mockTransport) Name() string   { return "mock-ssh" }
func (m *mockTransport) Target() string { return "osf-admin@vm1.osf.internal" }

func (m *mockTransport) Run(_ context.Context, script string) (string, error) {
	m.scripts = append(m.scripts, script)
	for substr, resp := range m.replies {
		if strings.Contains(script, substr) {
			return resp, nil
		}
	}
	if strings.Contains(script, "PREFLIGHT_OK") {
		return "PREFLIGHT_OK\n", nil
	}
	return "", nil
}

func (m *mockTransport) WriteFile(_ context.Context, path, mode, owner string, content []byte) error {
	if m.written == nil {
		m.written = make(map[string]string)
	}
	m.written[path+"|"+mode+"|"+owner] = string(content)
	return nil
}

func makeBootstrapTree(t *testing.T) *spec.FactoryTree {
	t.Helper()
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "factory.yaml"), []byte(`schemaVersion: "osfs/0.1"
name: bs-test
github:
  allowedActorIds: [42]
  branchPrefix: "factory/"
  draftPrOnly: true
projects:
  app:
    repo: "org/app"
    defaultRuntime: vm1
defaults:
  harness: codex
  timeout: 20m
  maxConcurrentRuns: 1
`), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "secrets"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "secrets/op-app.yaml"), []byte(`type: 1password
vault: "factory-app-dev"
`), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "runtimes"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "runtimes/vm1.yaml"), []byte(`location: remote
os: linux
arch: x86_64
slots: 1
isolation: vm
runnerLabels: ["self-hosted", "osf", "vm1"]
harnesses:
  codex:
    command: "codex"
    authMode: subscription
    sandboxMode: workspace-write
projects: [app]
`), 0o644)

	tree, err := spec.ValidateDir(dir)
	if err != nil {
		t.Fatalf("ValidateDir: %v", err)
	}
	return tree
}

func TestResolveTarget(t *testing.T) {
	rtRemote := spec.Runtime{Location: "remote"}
	tgt, tr := ResolveTarget("hetzner-1", rtRemote, "", "", nil, nil)
	if tgt != "hetzner-1.osf.internal" || tr != "ssh" {
		t.Fatalf("got (%q, %q), want (hetzner-1.osf.internal, ssh)", tgt, tr)
	}

	tgt, tr = ResolveTarget("hetzner-1", rtRemote, "10.0.0.5", "", nil, nil)
	if tgt != "10.0.0.5" || tr != "ssh" {
		t.Fatalf("explicit host override failed: (%q, %q)", tgt, tr)
	}

	rtLocal := spec.Runtime{Location: "local"}
	tgt, tr = ResolveTarget("mac-vm", rtLocal, "", "", func(bin string) (string, error) {
		if bin == "orb" {
			return "/usr/local/bin/orb", nil
		}
		return "", os.ErrNotExist
	}, nil)
	if tgt != "mac-vm" || tr != "orb" {
		t.Fatalf("expected orb auto-detection, got (%q, %q)", tgt, tr)
	}
}

func TestBootstrapStatusAndRevoke(t *testing.T) {
	tree := makeBootstrapTree(t)
	tr := &mockTransport{}

	res, err := Bootstrap(context.Background(), tree, tr, BootstrapOptions{
		RuntimeName:             "vm1",
		ControlRepo:             "org/my-factory",
		OnePasswordServiceToken: "ops_token_test",
		RunnerRegToken:          "reg_tok_123",
	})
	if err != nil {
		t.Fatalf("Bootstrap failed: %v", err)
	}

	polVal, ok := tr.written["/etc/osf/runner-policy.yaml|0644|root:root"]
	if !ok || !strings.Contains(polVal, "org/app") {
		t.Fatalf("expected root-owned runner-policy.yaml, got keys: %v", tr.written)
	}
	envVal, ok := tr.written["/etc/osf/env|0600|osf-broker:osf-broker"]
	if !ok || !strings.Contains(envVal, "OP_SERVICE_ACCOUNT_TOKEN=ops_token_test") {
		t.Fatalf("expected 0600 osf-broker /etc/osf/env, got: %v", tr.written)
	}
	if !slices.Contains(res.ChecksPassed, "osf-agent denied read access to /etc/osf/env") {
		t.Fatalf("expected preflight check recorded, got %v", res.ChecksPassed)
	}

	// Status with matching SHA.
	tr.replies = map[string]string{
		"systemctl is-active": "SHA=" + res.PolicySHA256 + "\nSVC=active\nAUTH=valid\n",
	}
	st, err := Status(context.Background(), tree, tr, "vm1")
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if !st.PolicyInSync || st.RunnerService != "active" || st.CodexAuth != "valid" {
		t.Fatalf("unexpected StatusReport: %+v", st)
	}

	// Revoke.
	steps, err := Revoke(context.Background(), tr, "vm1", false)
	if err != nil || len(steps) == 0 {
		t.Fatalf("Revoke failed: %v", err)
	}
}

func TestBootstrapAndStatusNonCodexMultiHarness(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "factory.yaml"), []byte(`schemaVersion: "osfs/0.1"
name: multi-harness
github:
  allowedActorIds: [42]
  branchPrefix: "factory/"
  draftPrOnly: true
projects:
  app:
    repo: "org/app"
    defaultRuntime: vm1
defaults:
  harness: antigravity
  timeout: 20m
  maxConcurrentRuns: 1
`), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "secrets"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "secrets/op-app.yaml"), []byte("type: env\nprefix: \"OSF_\"\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "runtimes"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "runtimes/vm1.yaml"), []byte(`location: remote
os: linux
arch: x86_64
slots: 1
isolation: vm
runnerLabels: ["self-hosted", "osf", "vm1"]
harnesses:
  antigravity:
    command: "agy"
    authMode: subscription
    sandboxMode: workspace-write
  muse:
    command: "muse"
    authMode: subscription
    sandboxMode: workspace-write
  opencode:
    command: "opencode"
    authMode: subscription
    sandboxMode: workspace-write
  deepseek:
    command: "dsh"
    authMode: api-key
    sandboxMode: workspace-write
projects: [app]
`), 0o644)

	tree, err := spec.ValidateDir(dir)
	if err != nil {
		t.Fatalf("ValidateDir: %v", err)
	}

	tr := &mockTransport{}
	res, err := Bootstrap(context.Background(), tree, tr, BootstrapOptions{
		RuntimeName: "vm1",
		ControlRepo: "org/my-factory",
	})
	if err != nil {
		t.Fatalf("Bootstrap failed: %v", err)
	}

	// Preflight script must require agy, muse, opencode, dsh — and must NOT require codex.
	preflight := tr.scripts[0]
	for _, want := range []string{"'agy'", "'dsh'", "'muse'", "'opencode'"} {
		if !strings.Contains(preflight, want) {
			t.Fatalf("expected preflight to verify %s, got:\n%s", want, preflight)
		}
	}
	if strings.Contains(preflight, "codex") {
		t.Fatalf("non-codex runtime preflight should not require codex:\n%s", preflight)
	}

	// Verify opencode auth check ran automatically.
	joined := strings.Join(tr.scripts, "\n")
	if !strings.Contains(joined, "opencode auth list") {
		t.Fatalf("expected bootstrap to run opencode auth check, got:\n%s", joined)
	}

	tr.replies = map[string]string{
		"systemctl is-active": "SHA=" + res.PolicySHA256 + "\nSVC=active\nAUTH_opencode=valid\n",
	}
	st, err := Status(context.Background(), tree, tr, "vm1")
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if !st.PolicyInSync || st.RunnerService != "active" || st.HarnessAuth["opencode"] != "valid" {
		t.Fatalf("unexpected non-codex StatusReport: %+v", st)
	}
}
