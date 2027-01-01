package doctor

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

func makeHealthyFactory(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeTestFile(t, dir, "factory.yaml", `schemaVersion: "osfs/0.1"
name: test-factory
github:
  allowedActorIds: [2017148]
  branchPrefix: "factory/"
  draftPrOnly: true
projects:
  app:
    repo: "myorg/app"
    defaultRuntime: local
    secrets:
      API_TOKEN: "local-env://API_TOKEN"
defaults:
  harness: codex
  timeout: 30m
  maxConcurrentRuns: 2
`)
	writeTestFile(t, dir, "secrets/local-env.yaml", `type: env
prefix: "OSF_DEV_"
`)
	writeTestFile(t, dir, "triggers/github.yaml", `type: webhook
provider: github
auth:
  type: hmac-sha256
  secretBinding: GITHUB_WEBHOOK_SECRET
`)
	writeTestFile(t, dir, "runtimes/local.yaml", `location: local
os: linux
arch: arm64
slots: 2
isolation: vm
runnerLabels: ["self-hosted", "osf", "local"]
harnesses:
  codex:
    command: "codex"
    authMode: subscription
    sandboxMode: workspace-write
projects: [app]
`)
	writeTestFile(t, dir, "automations/fix.md", `---
project: app
concurrency: queue
triggers:
  - name: github
    event: issue_labeled
---
Fix issue cleanly.
`)
	return dir
}

func TestDoctorHealthyFactory(t *testing.T) {
	dir := makeHealthyFactory(t)
	rep, err := Run(context.Background(), Options{
		FactoryDir: dir,
		Scope:      ScopeAll,
		LookupEnv: func(k string) (string, bool) {
			if k == "OSF_DEV_API_TOKEN" {
				return "present", true
			}
			return "", false
		},
	})
	if err != nil {
		t.Fatalf("doctor.Run failed: %v", err)
	}
	if !rep.Summary.OK || rep.Summary.Fail != 0 {
		t.Fatalf("expected OK report, got summary=%+v findings=%+v", rep.Summary, rep.Findings)
	}
}

func TestDoctorScanSecretsNeverLeaksSecretValues(t *testing.T) {
	dir := makeHealthyFactory(t)
	leakedToken := "sk-live-SUPERSECRETVALUE9876543210ABC"
	leakedLiteral := "LiteralSecretValueShouldNeverEcho999"

	writeTestFile(t, dir, "factory.yaml", `schemaVersion: "osfs/0.1"
name: test-factory
github:
  allowedActorIds: [2017148]
  branchPrefix: "factory/"
  draftPrOnly: true
projects:
  app:
    repo: "myorg/app"
    defaultRuntime: local
    secrets:
      API_KEY: "`+leakedToken+`"
      token: "`+leakedLiteral+`"
defaults:
  harness: codex
  timeout: 30m
  maxConcurrentRuns: 2
`)

	rep, err := Run(context.Background(), Options{
		FactoryDir: dir,
		Scope:      ScopeSecrets,
	})
	if err != nil {
		t.Fatalf("doctor.Run secrets: %v", err)
	}
	if rep.Summary.OK || rep.Summary.Fail < 2 {
		t.Fatalf("expected >= 2 secret failures, got %+v", rep.Findings)
	}

	rawJSON, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	var textBuf bytes.Buffer
	FormatTable(&textBuf, rep)

	for _, output := range []string{string(rawJSON), textBuf.String()} {
		if strings.Contains(output, leakedToken) {
			t.Fatalf("doctor output leaked token value %q", leakedToken)
		}
		if strings.Contains(output, leakedLiteral) {
			t.Fatalf("doctor output leaked sensitive YAML literal %q", leakedLiteral)
		}
	}
}

func TestDoctorManifestDriftAndUnusedTrigger(t *testing.T) {
	dir := makeHealthyFactory(t)
	writeTestFile(t, dir, "triggers/unused.yaml", `type: cron
cron: "0 5 * * *"
`)
	manifestFile := filepath.Join(dir, "manifest.json")
	writeTestFile(t, dir, "manifest.json", `{"stale": true}`)

	rep, err := Run(context.Background(), Options{
		FactoryDir:   dir,
		Scope:        ScopeIngress,
		ManifestPath: manifestFile,
	})
	if err != nil {
		t.Fatalf("doctor.Run ingress: %v", err)
	}
	if rep.Summary.OK || rep.Summary.Fail != 1 {
		t.Fatalf("expected manifest drift failure, got %+v", rep.Findings)
	}
	if rep.Summary.Warn != 1 {
		t.Fatalf("expected 1 unused trigger warning, got %+v", rep.Findings)
	}
}

func TestDoctorArtifactsScopeAndLocalShim(t *testing.T) {
	dir := makeHealthyFactory(t)
	storePath := filepath.Join(t.TempDir(), "state-root")
	writeTestFile(t, dir, "artifacts/unused-local.yaml", `type: local
path: "`+storePath+`"
prefix: "state/"
`)
	rep, err := Run(context.Background(), Options{
		FactoryDir: dir,
		Scope:      ScopeArtifacts,
		LocalShim:  true,
	})
	if err != nil {
		t.Fatalf("doctor.Run artifacts: %v", err)
	}
	if !rep.Summary.OK || rep.Summary.Fail != 0 {
		t.Fatalf("expected OK artifacts report, got summary=%+v findings=%+v", rep.Summary, rep.Findings)
	}
	if rep.Summary.Warn != 1 {
		t.Fatalf("expected 1 unused store warning, got %+v", rep.Findings)
	}
	var sawShim, sawUnused bool
	for _, f := range rep.Findings {
		if f.Check == "artifacts.local_shim" && f.Status == StatusPass {
			sawShim = true
		}
		if f.Check == "artifacts.unused_store" && f.Status == StatusWarn {
			sawUnused = true
		}
	}
	if !sawShim || !sawUnused {
		t.Fatalf("expected artifacts.local_shim pass and artifacts.unused_store warn, got %+v", rep.Findings)
	}
}

func TestDoctorDispatchMatrix(t *testing.T) {
	dir := makeHealthyFactory(t)
	rep, err := Run(context.Background(), Options{
		FactoryDir: dir,
		Scope:      ScopeIngress,
	})
	if err != nil {
		t.Fatalf("doctor.Run ingress: %v", err)
	}
	var sawMatrixPass bool
	for _, f := range rep.Findings {
		if f.Check == "ingress.dispatch_matrix" && f.Status == StatusPass {
			sawMatrixPass = true
		}
	}
	if !sawMatrixPass {
		t.Fatalf("expected ingress.dispatch_matrix pass, got %+v", rep.Findings)
	}

	// Remove the trigger referenced by the automation -> spec validation or dispatch matrix fails cleanly.
	writeTestFile(t, dir, "automations/fix.md", `---
project: app
concurrency: queue
triggers:
  - name: github
    event: issue_labeled
---
Fix issue cleanly.
`)
	writeTestFile(t, dir, "triggers/github.yaml", `type: webhook
provider: github
enabled: false
auth:
  type: hmac-sha256
  secretBinding: GITHUB_WEBHOOK_SECRET
`)
	failRep, err := Run(context.Background(), Options{
		FactoryDir: dir,
		Scope:      ScopeIngress,
	})
	if err != nil {
		t.Fatalf("doctor.Run ingress fail case: %v", err)
	}
	if failRep.Summary.OK || failRep.Summary.Fail == 0 {
		t.Fatalf("expected failing dispatch matrix when trigger disabled, got %+v", failRep.Findings)
	}
}
