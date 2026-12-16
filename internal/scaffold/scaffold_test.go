package scaffold

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func TestInitWithOptionsAutoPopulatesActorID(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my-factory")

	res, err := InitWithOptions(context.Background(), dir, InitOptions{
		DetectActor: func(context.Context) (*Actor, error) {
			return &Actor{ID: 2017148, Login: "ifokeev"}, nil
		},
	})
	if err != nil {
		t.Fatalf("InitWithOptions failed: %v", err)
	}
	if res.DetectedActor == nil || res.DetectedActor.ID != 2017148 || res.DetectedActor.Login != "ifokeev" {
		t.Fatalf("unexpected DetectedActor: %+v", res.DetectedActor)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "factory.yaml"))
	if err != nil {
		t.Fatalf("read factory.yaml: %v", err)
	}
	content := string(raw)
	if !strings.Contains(content, "- 2017148 # ifokeev") {
		t.Fatalf("expected factory.yaml to contain populated actor ID comment, got:\n%s", content)
	}
	if strings.Contains(content, "12345") {
		t.Fatalf("expected placeholder 12345 to be replaced, got:\n%s", content)
	}

	tree, err := spec.ValidateDir(dir)
	if err != nil {
		t.Fatalf("populated template failed ValidateDir: %v", err)
	}
	if !slices.Equal(tree.Factory.GitHub.AllowedActorIds, []int64{2017148}) {
		t.Fatalf("expected AllowedActorIds [2017148], got %v", tree.Factory.GitHub.AllowedActorIds)
	}
	manifest, err := spec.CompileManifest(tree)
	if err != nil {
		t.Fatalf("populated template failed CompileManifest: %v", err)
	}
	if !slices.Equal(manifest.AllowedActorIds, []int64{2017148}) {
		t.Fatalf("expected manifest AllowedActorIds [2017148], got %v", manifest.AllowedActorIds)
	}
}

func TestInitWithOptionsFallbackAndSanitization(t *testing.T) {
	t.Run("fallback on detect error", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "fallback-factory")
		res, err := InitWithOptions(context.Background(), dir, InitOptions{
			DetectActor: func(context.Context) (*Actor, error) {
				return nil, errors.New("not logged in")
			},
		})
		if err != nil {
			t.Fatalf("expected InitWithOptions to succeed on detect error: %v", err)
		}
		if res.DetectedActor != nil {
			t.Fatalf("expected nil DetectedActor on error, got %+v", res.DetectedActor)
		}
		tree, err := spec.ValidateDir(dir)
		if err != nil {
			t.Fatalf("fallback template failed ValidateDir: %v", err)
		}
		if !slices.Equal(tree.Factory.GitHub.AllowedActorIds, []int64{12345}) {
			t.Fatalf("expected placeholder AllowedActorIds [12345], got %v", tree.Factory.GitHub.AllowedActorIds)
		}
	})

	t.Run("skip detect ignores DetectActor", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "skip-factory")
		called := false
		res, err := InitWithOptions(context.Background(), dir, InitOptions{
			SkipDetect: true,
			DetectActor: func(context.Context) (*Actor, error) {
				called = true
				return &Actor{ID: 999, Login: "should-not-run"}, nil
			},
		})
		if err != nil {
			t.Fatalf("InitWithOptions failed: %v", err)
		}
		if called {
			t.Fatal("DetectActor should not be invoked when SkipDetect is true")
		}
		if res.DetectedActor != nil {
			t.Fatalf("expected nil DetectedActor when skipped, got %+v", res.DetectedActor)
		}
	})

	t.Run("sanitizes unsafe login characters", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "sanitize-factory")
		res, err := InitWithOptions(context.Background(), dir, InitOptions{
			DetectActor: func(context.Context) (*Actor, error) {
				return &Actor{ID: 4242, Login: "alice\n    - 99999 # injected"}, nil
			},
		})
		if err != nil {
			t.Fatalf("InitWithOptions failed: %v", err)
		}
		if res.DetectedActor == nil || res.DetectedActor.Login != "alice-99999injected" {
			t.Fatalf("unexpected sanitized Login: %+v", res.DetectedActor)
		}
		tree, err := spec.ValidateDir(dir)
		if err != nil {
			t.Fatalf("sanitized template failed ValidateDir: %v", err)
		}
		if !slices.Equal(tree.Factory.GitHub.AllowedActorIds, []int64{4242}) {
			t.Fatalf("expected AllowedActorIds [4242] only, got %v", tree.Factory.GitHub.AllowedActorIds)
		}
	})
}

func TestInitMultiToolAndUpgradePreservesUserConfig(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "multi-tool")
	res, err := InitWithOptions(context.Background(), dir, InitOptions{
		SkipDetect: true,
		Tools:      []string{"claude", "cursor", "codex"},
	})
	if err != nil {
		t.Fatalf("InitWithOptions multi-tool failed: %v", err)
	}

	for _, rel := range []string{
		"AGENTS.md",
		".agents/skills/configure-factory/SKILL.md",
		".claude/rules/osf.md",
		".claude/skills/configure-factory/SKILL.md",
		".cursor/rules/osf.mdc",
	} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Fatalf("expected %s to exist: %v", rel, err)
		}
	}
	if len(res.Tools) != 3 {
		t.Fatalf("expected 3 resolved tools, got %v", res.Tools)
	}

	// Modify user factory.yaml & AGENTS.md, corrupt bundled skill, and verify Upgrade behavior.
	customFactory := filepath.Join(dir, "factory.yaml")
	origFactory, _ := os.ReadFile(customFactory)
	modifiedFactory := string(origFactory) + "\n# user comment preserved\n"
	_ = os.WriteFile(customFactory, []byte(modifiedFactory), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# Custom Team AGENTS\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".claude", "skills", "configure-factory", "SKILL.md"), []byte("stale"), 0o644)

	dryRes, err := Upgrade(dir, UpgradeOptions{DryRun: true, Workflows: true})
	if err != nil {
		t.Fatalf("Upgrade dry-run: %v", err)
	}
	if !slices.Contains(dryRes.Updated, ".claude/skills/configure-factory/SKILL.md") {
		t.Fatalf("expected stale skill in dry-run Updated, got %+v", dryRes)
	}
	// Dry run must not mutate disk.
	staleNow, _ := os.ReadFile(filepath.Join(dir, ".claude", "skills", "configure-factory", "SKILL.md"))
	if string(staleNow) != "stale" {
		t.Fatalf("dry-run modified disk: %q", string(staleNow))
	}

	upRes, err := Upgrade(dir, UpgradeOptions{Workflows: true})
	if err != nil {
		t.Fatalf("Upgrade failed: %v", err)
	}
	if !slices.Contains(upRes.Updated, ".claude/skills/configure-factory/SKILL.md") {
		t.Fatalf("expected stale skill in Updated, got %+v", upRes)
	}

	// User config and non-forced AGENTS.md remain intact.
	afterFactory, _ := os.ReadFile(customFactory)
	if string(afterFactory) != modifiedFactory {
		t.Fatal("Upgrade overwrote user factory.yaml")
	}
	afterAgents, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if string(afterAgents) != "# Custom Team AGENTS\n" {
		t.Fatal("Upgrade without --force overwrote AGENTS.md")
	}

	// Reject unknown tool cleanly.
	if _, err := InitWithOptions(context.Background(), filepath.Join(t.TempDir(), "bad"), InitOptions{
		SkipDetect: true,
		Tools:      []string{"bogus-tool"},
	}); err == nil {
		t.Fatal("expected error for unsupported --tool")
	}
}
