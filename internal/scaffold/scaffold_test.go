package scaffold

import (
	"path/filepath"
	"testing"

	"github.com/open-software-factory/open-software-factory/internal/spec"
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

	// Refuses non-empty dir without --force.
	if _, err := Init(dir, false); err == nil {
		t.Fatal("expected Init to refuse non-empty directory without force")
	}
}
