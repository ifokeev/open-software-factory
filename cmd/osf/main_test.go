package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ifokeev/open-software-factory/internal/state"
)

func TestCLIHelpAndSubcommandsJSON(t *testing.T) {
	t.Run("help --json emits schema catalog", func(t *testing.T) {
		var out bytes.Buffer
		if err := runWithWriters([]string{"help", "--json"}, strings.NewReader(""), &out); err != nil {
			t.Fatalf("help --json failed: %v", err)
		}
		var cat CLISchemaCatalog
		if err := json.Unmarshal(out.Bytes(), &cat); err != nil {
			t.Fatalf("unmarshal help --json: %v", err)
		}
		if cat.Name != "osf" || len(cat.Commands) < 12 {
			t.Fatalf("unexpected CLI schema catalog: %+v", cat)
		}
	})

	t.Run("help doctor --json emits command schema", func(t *testing.T) {
		var out bytes.Buffer
		if err := runWithWriters([]string{"help", "doctor", "--json"}, strings.NewReader(""), &out); err != nil {
			t.Fatalf("help doctor --json failed: %v", err)
		}
		var cmd CommandSchema
		if err := json.Unmarshal(out.Bytes(), &cmd); err != nil {
			t.Fatalf("unmarshal help doctor --json: %v", err)
		}
		if cmd.Name != "doctor" || len(cmd.Flags) == 0 {
			t.Fatalf("unexpected doctor command schema: %+v", cmd)
		}
	})

	t.Run("validate and doctor template --json", func(t *testing.T) {
		tplDir := filepath.Join("..", "..", "template")

		var valOut bytes.Buffer
		if err := runWithWriters([]string{"validate", tplDir, "--json"}, strings.NewReader(""), &valOut); err != nil {
			t.Fatalf("validate template --json failed: %v", err)
		}
		var valRes map[string]any
		if err := json.Unmarshal(valOut.Bytes(), &valRes); err != nil || valRes["valid"] != true {
			t.Fatalf("unexpected validate --json output: %s err=%v", valOut.String(), err)
		}

		var docOut bytes.Buffer
		if err := runWithWriters([]string{"doctor", "secrets", tplDir, "--json"}, strings.NewReader(""), &docOut); err != nil {
			t.Fatalf("doctor secrets template --json failed: %v", err)
		}
		if !strings.Contains(docOut.String(), `"ok": true`) {
			t.Fatalf("expected ok:true in doctor --json output: %s", docOut.String())
		}
	})

	t.Run("version --json and __complete automations", func(t *testing.T) {
		var verOut bytes.Buffer
		if err := runWithWriters([]string{"version", "--json"}, strings.NewReader(""), &verOut); err != nil {
			t.Fatalf("version --json failed: %v", err)
		}
		if !strings.Contains(verOut.String(), `"schemaVersion": "osfs/0.1"`) {
			t.Fatalf("unexpected version --json output: %s", verOut.String())
		}

		var compOut bytes.Buffer
		if err := runWithWriters([]string{"__complete", "automations", filepath.Join("..", "..", "template")}, strings.NewReader(""), &compOut); err != nil {
			t.Fatalf("__complete failed: %v", err)
		}
		lines := strings.Fields(compOut.String())
		if !slices.Contains(lines, "fix-issue") {
			t.Fatalf("expected fix-issue in completion output, got %v", lines)
		}
	})

	t.Run("state list show and reset --json with --state-dir", func(t *testing.T) {
		dir := t.TempDir()
		store := &state.FileStore{BaseDir: dir}
		st, _, err := state.ValidateAndMerge(nil, []byte(`{"cursor":{"page":3},"data":{"ok":true}}`), state.MergeOptions{
			AutomationID: "nightly",
			Project:      "app",
			Now:          time.Date(2026, 12, 16, 18, 0, 0, 0, time.UTC),
		})
		if err != nil {
			t.Fatalf("ValidateAndMerge: %v", err)
		}
		if _, err := store.Save(context.Background(), st, "", nil); err != nil {
			t.Fatalf("Save: %v", err)
		}

		var listOut bytes.Buffer
		if err := runWithWriters([]string{"state", "list", "--state-dir", dir, "--json"}, strings.NewReader(""), &listOut); err != nil {
			t.Fatalf("state list --json failed: %v", err)
		}
		if !strings.Contains(listOut.String(), `"automationId": "nightly"`) {
			t.Fatalf("unexpected state list output: %s", listOut.String())
		}

		var showOut bytes.Buffer
		if err := runWithWriters([]string{"state", "show", "nightly", "--project", "app", "--state-dir", dir, "--json"}, strings.NewReader(""), &showOut); err != nil {
			t.Fatalf("state show --json failed: %v", err)
		}
		if !strings.Contains(showOut.String(), `"page": 3`) {
			t.Fatalf("unexpected state show output: %s", showOut.String())
		}

		var resetOut bytes.Buffer
		if err := runWithWriters([]string{"state", "reset", "nightly", "--project", "app", "--state-dir", dir, "--json"}, strings.NewReader(""), &resetOut); err != nil {
			t.Fatalf("state reset --json failed: %v", err)
		}
		if !strings.Contains(resetOut.String(), `"reset": true`) {
			t.Fatalf("unexpected state reset output: %s", resetOut.String())
		}
	})

	t.Run("doctor artifacts --local-shim and state --store with local store", func(t *testing.T) {
		factoryDir := t.TempDir()
		storeDir := filepath.Join(t.TempDir(), "art-store")
		write := func(rel, body string) {
			p := filepath.Join(factoryDir, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatalf("mkdir %s: %v", p, err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatalf("write %s: %v", p, err)
			}
		}
		write("factory.yaml", `schemaVersion: "osfs/0.1"
name: test-art
github:
  allowedActorIds: [11111]
  branchPrefix: "factory/"
  draftPrOnly: true
projects:
  app:
    repo: "org/app"
    defaultRuntime: local
defaults:
  harness: codex
  timeout: 15m
  maxConcurrentRuns: 1
`)
		write("secrets/envp.yaml", "type: env\nprefix: \"OSF_\"\n")
		write("artifacts/local-art.yaml", "type: local\npath: \""+storeDir+"\"\nprefix: \"state/\"\n")
		write("runtimes/local.yaml", `location: local
os: linux
arch: arm64
slots: 1
isolation: vm
runnerLabels: ["self-hosted", "osf"]
harnesses:
  codex:
    command: codex
    authMode: subscription
    sandboxMode: workspace-write
projects: [app]
`)
		write("automations/sweep.md", `---
project: app
concurrency: queue
triggers: [manual]
state:
  enabled: true
  artifacts: local-art
---
Run sweep.
`)

		var docOut bytes.Buffer
		if err := runWithWriters([]string{"doctor", "artifacts", factoryDir, "--local-shim", "--json"}, strings.NewReader(""), &docOut); err != nil {
			t.Fatalf("doctor artifacts --local-shim failed: %v\n%s", err, docOut.String())
		}
		if !strings.Contains(docOut.String(), `"check": "artifacts.local_shim"`) || !strings.Contains(docOut.String(), `"ok": true`) {
			t.Fatalf("unexpected doctor artifacts output: %s", docOut.String())
		}

		// Seed local store using FileStore and inspect via `osf state show --store local-art`.
		fsStore := &state.FileStore{BaseDir: storeDir}
		st, _, err := state.ValidateAndMerge(nil, []byte(`{"cursor":{"rev":9}}`), state.MergeOptions{
			AutomationID: "sweep",
			Project:      "app",
			Now:          time.Date(2026, 12, 16, 18, 0, 0, 0, time.UTC),
		})
		if err != nil {
			t.Fatalf("ValidateAndMerge: %v", err)
		}
		if _, err := fsStore.Save(context.Background(), st, "", nil); err != nil {
			t.Fatalf("Save: %v", err)
		}

		var showOut bytes.Buffer
		if err := runWithWriters([]string{"state", "show", "sweep", factoryDir, "--store", "local-art", "--json"}, strings.NewReader(""), &showOut); err != nil {
			t.Fatalf("state show --store local-art failed: %v\n%s", err, showOut.String())
		}
		if !strings.Contains(showOut.String(), `"rev": 9`) {
			t.Fatalf("unexpected state show --store output: %s", showOut.String())
		}
	})
}
