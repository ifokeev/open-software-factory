package spec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

func makeValidTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	writeFile(t, dir, "factory.yaml", `schemaVersion: "osfs/0.1"
name: test-factory
github:
  appId: "12345"
  allowedActorIds: [2017148]
  branchPrefix: "factory/"
  draftPrOnly: true
secretProviders:
  op-payments:
    type: 1password
    vault: "factory-payments-dev"
  local-env:
    type: env
    prefix: "OSF_DEV_"
projects:
  payments-api:
    repo: "myorg/payments-api"
    defaultRuntime: local
    secrets:
      DB_URL: "op-payments://test-db/url"
      CERT_FILE:
        ref: "local-env://CERT_PEM"
        inject: file
defaults:
  harness: codex
  timeout: 30m
  maxConcurrentRuns: 2
`)

	writeFile(t, dir, "runtimes/local.yaml", `description: Local test runner
location: local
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
projects: [payments-api]
`)

	writeFile(t, dir, "automations/fix-issue.md", `---
enabled: true
project: payments-api
concurrency: queue
triggers:
  - type: github
    event: issue_labeled
    label: "autopilot"
  - type: cron
    cron: "0 3 * * 1"
  - type: manual
---
Fix the labeled issue and open a draft PR on factory/*.
`)

	writeFile(t, dir, "skills/pr-hygiene/SKILL.md", `---
name: pr-hygiene
description: Keep PR diffs minimal and include exact verification commands.
---
# PR Hygiene
Only touch files directly related to the task.
`)
	return dir
}

func TestValidateAndCompileValidTree(t *testing.T) {
	dir := makeValidTree(t)
	writeFile(t, dir, "automations/paused-audit.md", `---
enabled: false
project: payments-api
concurrency: ignore
approvalEnvironment: prod-gate
triggers:
  - type: cron
    cron: "0 4 * * *"
---
DO_NOT_LEAK_PROMPT
`)

	tree, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("expected valid tree, got error: %v", err)
	}
	if tree.Factory.Name != "test-factory" {
		t.Fatalf("unexpected factory name: %s", tree.Factory.Name)
	}

	manifest, err := CompileManifest(tree)
	if err != nil {
		t.Fatalf("CompileManifest failed: %v", err)
	}
	if len(manifest.Routes) != 1 {
		t.Fatalf("expected 1 route, got %d", len(manifest.Routes))
	}
	if len(manifest.CronJobs) != 1 || manifest.CronJobs[0].Cron != "0 3 * * 1" {
		t.Fatalf("unexpected cronJobs: %+v", manifest.CronJobs)
	}
	if len(manifest.Automations) != 2 {
		t.Fatalf("expected 2 manifest automations (enabled + disabled), got %d", len(manifest.Automations))
	}
	if manifest.Automations[0].ID != "fix-issue" || !manifest.Automations[0].Enabled || manifest.Automations[0].Harness != "codex" {
		t.Fatalf("unexpected first manifest automation: %+v", manifest.Automations[0])
	}
	if manifest.Automations[1].ID != "paused-audit" || manifest.Automations[1].Enabled || manifest.Automations[1].ApprovalEnvironment != "prod-gate" {
		t.Fatalf("unexpected disabled manifest automation: %+v", manifest.Automations[1])
	}
}

func TestValidateRejectsInvalidCases(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(t *testing.T, dir string)
		wantErr string
	}{
		{
			name: "unknown secret provider",
			mutate: func(t *testing.T, dir string) {
				writeFile(t, dir, "factory.yaml", strings.ReplaceAll(
					mustRead(t, filepath.Join(dir, "factory.yaml")),
					"op-payments://test-db/url",
					"missing-provider://test-db/url",
				))
			},
			wantErr: "undeclared secretProvider",
		},
		{
			name: "plaintext token rejected",
			mutate: func(t *testing.T, dir string) {
				writeFile(t, dir, "factory.yaml", strings.ReplaceAll(
					mustRead(t, filepath.Join(dir, "factory.yaml")),
					"op-payments://test-db/url",
					"ops_eyJabcdefghijklmnop",
				))
			},
			wantErr: "plaintext secret",
		},
		{
			name: "automation project not in runtime allowlist",
			mutate: func(t *testing.T, dir string) {
				writeFile(t, dir, "runtimes/local.yaml", strings.ReplaceAll(
					mustRead(t, filepath.Join(dir, "runtimes/local.yaml")),
					"projects: [payments-api]",
					"projects: [other-proj]",
				))
				writeFile(t, dir, "factory.yaml", strings.ReplaceAll(
					mustRead(t, filepath.Join(dir, "factory.yaml")),
					"projects:\n",
					"projects:\n  other-proj:\n    repo: \"myorg/other-proj\"\n    defaultRuntime: local\n",
				))
			},
			wantErr: "not in runtime",
		},
		{
			name: "invalid 6-field cron rejected",
			mutate: func(t *testing.T, dir string) {
				writeFile(t, dir, "automations/fix-issue.md", strings.ReplaceAll(
					mustRead(t, filepath.Join(dir, "automations/fix-issue.md")),
					`"0 3 * * 1"`,
					`"0 0 3 * * 1"`,
				))
			},
			wantErr: "invalid 5-field UTC cron",
		},
		{
			name: "skill slug mismatch rejected",
			mutate: func(t *testing.T, dir string) {
				writeFile(t, dir, "skills/pr-hygiene/SKILL.md", `---
name: wrong-slug
description: Mismatched name.
---
Body.
`)
			},
			wantErr: "must match directory slug",
		},
		{
			name: "unknown top-level key rejected by schema",
			mutate: func(t *testing.T, dir string) {
				writeFile(t, dir, "factory.yaml", mustRead(t, filepath.Join(dir, "factory.yaml"))+"\nunknownKey: true\n")
			},
			wantErr: "schema validation failed",
		},
		{
			name: "undeclared provider in appPrivateKeyRef rejected",
			mutate: func(t *testing.T, dir string) {
				writeFile(t, dir, "factory.yaml", strings.ReplaceAll(
					mustRead(t, filepath.Join(dir, "factory.yaml")),
					`appId: "12345"`,
					"appId: \"12345\"\n  appPrivateKeyRef: \"missing-op://github/pem\"",
				))
			},
			wantErr: "appPrivateKeyRef references undeclared secretProvider",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := makeValidTree(t)
			tc.mutate(t, dir)
			_, err := ValidateDir(dir)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}

func TestValidateAcceptsAppPrivateKeyRef(t *testing.T) {
	dir := makeValidTree(t)
	writeFile(t, dir, "factory.yaml", strings.ReplaceAll(
		mustRead(t, filepath.Join(dir, "factory.yaml")),
		`appId: "12345"`,
		"appId: \"12345\"\n  appPrivateKeyRef: \"op-payments://github-app/pem\"",
	))
	tree, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("expected valid appPrivateKeyRef, got: %v", err)
	}
	if tree.Factory.GitHub.AppPrivateKeyRef != "op-payments://github-app/pem" {
		t.Fatalf("unexpected AppPrivateKeyRef: %q", tree.Factory.GitHub.AppPrivateKeyRef)
	}
}

func TestResolveDispatch(t *testing.T) {
	dir := makeValidTree(t)
	tree, err := ValidateDir(dir)
	if err != nil {
		t.Fatalf("ValidateDir: %v", err)
	}

	plan, err := ResolveDispatch(tree, DispatchRequest{
		AutomationID: "fix-issue",
		Repo:         "myorg/payments-api",
		TriggerType:  "github",
		Event:        "issue_labeled",
		Label:        "autopilot",
		ActorID:      2017148,
		ItemNumber:   19,
	})
	if err != nil {
		t.Fatalf("ResolveDispatch valid github trigger failed: %v", err)
	}
	if plan.ConcurrencyGroup != "osf-myorg/payments-api-fix-issue-19" || plan.Runtime != "local" || plan.EffectiveActorID != 2017148 {
		t.Fatalf("unexpected DispatchPlan: %+v", plan)
	}

	// Unallowlisted actor denied.
	if _, err := ResolveDispatch(tree, DispatchRequest{
		AutomationID: "fix-issue",
		Repo:         "myorg/payments-api",
		TriggerType:  "manual",
		ActorID:      999999,
	}); err == nil {
		t.Fatal("expected unallowlisted actor to fail ResolveDispatch")
	}

	// Repo mismatch denied.
	if _, err := ResolveDispatch(tree, DispatchRequest{
		AutomationID: "fix-issue",
		Repo:         "myorg/other-repo",
		TriggerType:  "manual",
		ActorID:      2017148,
	}); err == nil {
		t.Fatal("expected mismatched repo to fail ResolveDispatch")
	}

	// Cron falls back to first allowedActorId when actorId is 0.
	cronPlan, err := ResolveDispatch(tree, DispatchRequest{
		AutomationID: "fix-issue",
		Repo:         "myorg/payments-api",
		TriggerType:  "cron",
	})
	if err != nil || cronPlan.EffectiveActorID != 2017148 {
		t.Fatalf("unexpected cron DispatchPlan: %+v, err=%v", cronPlan, err)
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}
