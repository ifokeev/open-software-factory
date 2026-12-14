package status

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ifokeev/open-software-factory/internal/bootstrap"
	"github.com/ifokeev/open-software-factory/internal/spec"
)

func makeStatusFactory(t *testing.T) *spec.FactoryTree {
	t.Helper()
	dir := t.TempDir()

	write := func(rel, content string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("factory.yaml", `schemaVersion: "osfs/0.1"
name: status-factory
github:
  appId: "12345"
  allowedActorIds: [2017148]
  branchPrefix: "factory/"
  draftPrOnly: true
projects:
  my-app:
    repo: "myorg/my-app"
    defaultRuntime: local
defaults:
  harness: codex
  timeout: 30m
  maxConcurrentRuns: 2
`)
	write("secrets/local-env.yaml", `type: env
prefix: "OSF_DEV_"
`)
	write("triggers/github.yaml", `type: webhook
provider: github
auth:
  type: hmac-sha256
  secretBinding: GITHUB_WEBHOOK_SECRET
`)
	write("triggers/nightly-315.yaml", `type: cron
cron: "15 3 * * *"
`)
	write("triggers/hourly-disabled.yaml", `type: cron
cron: "0 * * * *"
`)
	write("triggers/paused-trig.yaml", `type: cron
enabled: false
cron: "*/10 * * * *"
`)
	write("runtimes/local.yaml", `location: local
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
projects: [my-app]
`)
	write("automations/nightly-deps.md", `---
enabled: true
project: my-app
concurrency: ignore
triggers:
  - nightly-315
  - paused-trig
---
Update minor dependencies safely.
`)
	write("automations/fix-issue.md", `---
enabled: true
project: my-app
concurrency: queue
approvalEnvironment: prod-gate
triggers:
  - name: github
    event: issue_labeled
    label: "autopilot"
  - manual
---
Fix labeled issue.
`)
	write("automations/paused-scan.md", `---
enabled: false
project: my-app
concurrency: ignore
triggers:
  - hourly-disabled
---
Disabled automation must not schedule.
`)

	tree, err := spec.ValidateDir(dir)
	if err != nil {
		t.Fatalf("ValidateDir failed: %v", err)
	}
	return tree
}

func TestParseRunTitle(t *testing.T) {
	p1, ok := ParseRunTitle("fix-issue · myorg/my-app #42 (webhook)")
	if !ok || p1.AutomationID != "fix-issue" || p1.Repo != "myorg/my-app" || p1.ItemNumber != 42 || p1.TriggerType != "webhook" {
		t.Fatalf("unexpected ParseRunTitle #1: %+v ok=%v", p1, ok)
	}

	p2, ok := ParseRunTitle("nightly-deps · myorg/my-app (cron)")
	if !ok || p2.AutomationID != "nightly-deps" || p2.ItemNumber != 0 || p2.TriggerType != "cron" {
		t.Fatalf("unexpected ParseRunTitle #2: %+v ok=%v", p2, ok)
	}

	if _, ok := ParseRunTitle("Open Software Factory Dispatch"); ok {
		t.Fatal("expected legacy workflow name not to match run-name pattern")
	}
}

func TestComputeUpcomingRunsUTC(t *testing.T) {
	tree := makeStatusFactory(t)
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

	runs, err := ComputeUpcomingRuns(tree, now, 24*time.Hour)
	if err != nil {
		t.Fatalf("ComputeUpcomingRuns failed: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("expected exactly 1 upcoming run (disabled cron skipped), got %d: %+v", len(runs), runs)
	}
	want := time.Date(2026, 12, 13, 3, 15, 0, 0, time.UTC)
	if !runs[0].ScheduledAt.Equal(want) || runs[0].AutomationID != "nightly-deps" {
		t.Fatalf("unexpected scheduled run: %+v", runs[0])
	}
}

type fakeRuntimeTransport struct {
	sha string
}

func (f *fakeRuntimeTransport) Name() string   { return "ssh" }
func (f *fakeRuntimeTransport) Target() string { return "osf-admin@local.osf.internal" }
func (f *fakeRuntimeTransport) Run(_ context.Context, _ string) (string, error) {
	return "SHA=" + f.sha + "\nSVC=active\nAUTH=valid\n", nil
}
func (f *fakeRuntimeTransport) WriteFile(_ context.Context, _, _, _ string, _ []byte) error {
	return nil
}

func TestCollectWithMockGitHubAndRuntimes(t *testing.T) {
	tree := makeStatusFactory(t)
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/myorg/my-factory/actions/workflows/factory-dispatch.yml/runs" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer gh_test_token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"workflow_runs": []map[string]any{
				{
					"id":             1001,
					"run_number":     17,
					"display_title":  "fix-issue · myorg/my-app #42 (github)",
					"status":         "waiting",
					"conclusion":     "",
					"created_at":     now.Add(-5 * time.Minute),
					"updated_at":     now.Add(-4 * time.Minute),
					"run_started_at": now.Add(-5 * time.Minute),
					"html_url":       "https://github.com/myorg/my-factory/actions/runs/1001",
				},
				{
					"id":             1000,
					"run_number":     16,
					"display_title":  "nightly-deps · myorg/my-app (cron)",
					"status":         "completed",
					"conclusion":     "success",
					"created_at":     now.Add(-7 * time.Hour),
					"updated_at":     now.Add(-6*time.Hour - 50*time.Minute),
					"run_started_at": now.Add(-7 * time.Hour),
					"html_url":       "https://github.com/myorg/my-factory/actions/runs/1000",
				},
			},
		})
	}))
	defer srv.Close()

	rep, err := Collect(context.Background(), tree, Options{
		ControlRepo:      "myorg/my-factory",
		Window:           24 * time.Hour,
		Limit:            10,
		CheckRuntimes:    true,
		GitHubAPIBaseURL: srv.URL,
		GitHubToken:      "gh_test_token",
		Now:              func() time.Time { return now },
		TransportFactory: func(_ string, _ spec.Runtime) (bootstrap.Transport, error) {
			return &fakeRuntimeTransport{sha: "deadbeef"}, nil
		},
	})
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if rep.GitHubError != "" {
		t.Fatalf("unexpected GitHubError: %s", rep.GitHubError)
	}
	if rep.WaitingRuns != 1 || rep.ActiveRuns != 0 || len(rep.RecentRuns) != 2 {
		t.Fatalf("unexpected run counts: waiting=%d active=%d recent=%d", rep.WaitingRuns, rep.ActiveRuns, len(rep.RecentRuns))
	}
	if len(rep.Runtimes) != 1 || rep.Runtimes[0].RunnerService != "active" || rep.Runtimes[0].CodexAuth != "valid" {
		t.Fatalf("unexpected runtime health: %+v", rep.Runtimes)
	}

	var buf bytes.Buffer
	FormatTable(&buf, rep, now)
	rendered := buf.String()
	for _, want := range []string{
		"status-factory",
		"fix-issue",
		"waiting_approval",
		"nightly-deps",
		"2026-12-13 03:15",
		"RUNTIMES",
		"osf-admin@local.osf.internal",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("formatted status output missing %q:\n%s", want, rendered)
		}
	}
}
