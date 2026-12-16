package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
}
