package policy

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ifokeev/open-software-factory/internal/spec"
)

func TestCompileAndVerifyPolicy(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "factory.yaml"), []byte(`schemaVersion: "osfs/0.1"
name: pol-test
github:
  allowedActorIds: [101, 202]
  branchPrefix: "factory/"
  draftPrOnly: true
projects:
  app:
    repo: "org/app"
    defaultRuntime: vm1
defaults:
  harness: codex
  timeout: 15m
  maxConcurrentRuns: 1
`), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "secrets"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "secrets/env.yaml"), []byte(`type: env
prefix: "OSF_"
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
    command: "/usr/local/bin/codex"
    authMode: subscription
    sandboxMode: workspace-write
projects: [app]
`), 0o644)

	tree, err := spec.ValidateDir(dir)
	if err != nil {
		t.Fatalf("ValidateDir: %v", err)
	}

	pol, err := CompileRunnerPolicy(tree, "vm1", "org/my-factory", "/var/lib/osf/work")
	if err != nil {
		t.Fatalf("CompileRunnerPolicy: %v", err)
	}
	raw, err := MarshalRunnerPolicy(pol)
	if err != nil {
		t.Fatalf("MarshalRunnerPolicy: %v", err)
	}
	polPath := filepath.Join(dir, "runner-policy.yaml")
	_ = os.WriteFile(polPath, raw, 0o644)

	loaded, err := LoadRunnerPolicy(polPath)
	if err != nil {
		t.Fatalf("LoadRunnerPolicy: %v", err)
	}

	// Allowed request passes.
	if err := VerifyRun(loaded, RunCheckRequest{
		Repo:        "org/app",
		ActorID:     101,
		HarnessName: "codex",
		Command:     "/usr/local/bin/codex",
		Workdir:     "/var/lib/osf/work/job-1",
	}); err != nil {
		t.Fatalf("expected valid run to pass, got: %v", err)
	}

	// Unallowlisted repo rejected.
	if err := VerifyRun(loaded, RunCheckRequest{Repo: "org/evil", ActorID: 101, HarnessName: "codex"}); err == nil {
		t.Fatal("expected unallowlisted repo to fail")
	}

	// Unallowlisted actor rejected.
	if err := VerifyRun(loaded, RunCheckRequest{Repo: "org/app", ActorID: 999, HarnessName: "codex"}); err == nil {
		t.Fatal("expected unallowlisted actor to fail")
	}

	// Escaped workdir rejected.
	if err := VerifyRun(loaded, RunCheckRequest{
		Repo:        "org/app",
		ActorID:     101,
		HarnessName: "codex",
		Workdir:     "/etc/osf",
	}); err == nil {
		t.Fatal("expected workdir escape to fail")
	}
}

func TestScrubMasterEnv(t *testing.T) {
	base := []string{
		"PATH=/usr/bin:/bin",
		"OP_SERVICE_ACCOUNT_TOKEN=ops_secret",
		"OP_CUSTOM=secret",
		"SOPS_AGE_KEY_FILE=/root/age.txt",
		"AWS_SECRET_ACCESS_KEY=aws_secret",
		"GITHUB_APP_PRIVATE_KEY=pem",
		"GH_TOKEN=ghp_123",
	}
	cleaned := ScrubMasterEnv(base, map[string]string{
		"DATABASE_URL":             "postgres://user:pass@host/db",
		"OP_SERVICE_ACCOUNT_TOKEN": "should_never_leak",
	})

	for _, entry := range cleaned {
		k, _, _ := strings.Cut(entry, "=")
		if k == "OP_SERVICE_ACCOUNT_TOKEN" || k == "OP_CUSTOM" || k == "SOPS_AGE_KEY_FILE" ||
			k == "AWS_SECRET_ACCESS_KEY" || k == "GITHUB_APP_PRIVATE_KEY" || k == "GH_TOKEN" {
			t.Fatalf("master credential leaked into child env: %s", entry)
		}
	}
	if !slices.Contains(cleaned, "DATABASE_URL=postgres://user:pass@host/db") {
		t.Fatalf("expected DATABASE_URL in scrubbed env, got %v", cleaned)
	}
}
