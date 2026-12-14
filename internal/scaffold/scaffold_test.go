package scaffold

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ifokeev/open-software-factory/internal/spec"
)

func TestInitProducesValidCompilableTree(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my-factory")

	created, err := Init(dir, false)
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if len(created) == 0 {
		t.Fatal("expected created files from template")
	}

	tree, err := spec.ValidateDir(dir)
	if err != nil {
		t.Fatalf("starter template failed ValidateDir: %v", err)
	}
	manifest, err := spec.CompileManifest(tree)
	if err != nil {
		t.Fatalf("starter template failed CompileManifest: %v", err)
	}
	if len(manifest.Routes) == 0 {
		t.Fatal("expected starter template manifest to emit at least one route")
	}

	for _, slug := range []string{"pr-hygiene", "conventional-commits"} {
		sk, ok := tree.Skills[slug]
		if !ok {
			t.Fatalf("expected starter skill %q to exist in scaffolded tree", slug)
		}
		if sk.Name != slug || sk.Description == "" || sk.Body == "" {
			t.Fatalf("unexpected starter skill metadata for %q: %+v", slug, sk)
		}
	}

	// Operator-facing local assistant instructions/skills must be scaffolded on disk
	// without leaking into global target-repo tree.Skills.
	for _, rel := range []string{"AGENTS.md", filepath.Join(".agents", "skills", "configure-factory", "SKILL.md")} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Fatalf("expected starter operator file %s to exist: %v", rel, err)
		}
	}
	if _, leaked := tree.Skills["configure-factory"]; leaked {
		t.Fatal("operator skill configure-factory must not be loaded into global target-repo tree.Skills")
	}

	// Refuses non-empty dir without --force.
	if _, err := Init(dir, false); err == nil {
		t.Fatal("expected Init to refuse non-empty directory without force")
	}
}
