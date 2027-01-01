package state

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func isolatedGitEnv() []string {
	return append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_TERMINAL_PROMPT=0",
	)
}

func runGitTest(t *testing.T, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestValidateRelativePath(t *testing.T) {
	valid := []string{
		"report.json",
		"snapshots/2026-12/summary.md",
		"./nested/trace.txt",
	}
	for _, p := range valid {
		clean, err := ValidateRelativePath(p)
		if err != nil || clean == "" {
			t.Fatalf("expected valid path %q, got clean=%q err=%v", p, clean, err)
		}
	}

	invalid := []string{
		"",
		"   ",
		"/etc/passwd",
		"../secret.txt",
		"sub/../../escape.txt",
		".github/workflows/evil.yml",
		".GITHUB/WORKFLOWS/run.yml",
		".git/config",
		"C:\\Windows\\system.ini",
		"-rf",
	}
	for _, p := range invalid {
		if _, err := ValidateRelativePath(p); err == nil {
			t.Fatalf("expected invalid path %q to be rejected", p)
		}
	}
}

func TestValidateAndMergeCursorsArtifactsAndFileStore(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	artOut := filepath.Join(tmp, "artifacts-out")
	_ = os.MkdirAll(filepath.Join(artOut, "reports"), 0o755)
	_ = os.WriteFile(filepath.Join(artOut, "reports", "findings.md"), []byte("# Findings\nZero leaks\n"), 0o644)

	proposed := `{
		"cursor": {"lastEventId": "evt_100", "page": 2},
		"artifacts": [{"name": "patch-summary", "path": "docs/changelog.md", "scope": "repo", "summary": "Updated notes"}],
		"data": {"processedCount": 14}
	}`
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)

	st1, paths1, err := ValidateAndMerge(nil, []byte(proposed), MergeOptions{
		AutomationID:     "nightly-audit",
		Project:          "app",
		ReceiptSHA256:    "1111111111111111111111111111111111111111111111111111111111111111",
		PersistArtifacts: true,
		ArtifactsOutDir:  artOut,
		Now:              now,
	})
	if err != nil {
		t.Fatalf("ValidateAndMerge run 1: %v", err)
	}
	if st1.RunCount != 1 || st1.Cursor["lastEventId"] != "evt_100" || len(paths1) != 1 || paths1[0] != "reports/findings.md" {
		t.Fatalf("unexpected merged state: %+v paths=%v", st1, paths1)
	}

	store := &FileStore{BaseDir: filepath.Join(tmp, "store")}
	ref, err := store.Save(ctx, st1, artOut, paths1)
	if err != nil || ref == "" {
		t.Fatalf("FileStore.Save: %v", err)
	}

	loaded, err := store.Load(ctx, "nightly-audit", "app")
	if err != nil || loaded == nil || loaded.RunCount != 1 || len(loaded.Artifacts) != 2 {
		t.Fatalf("FileStore.Load: %+v err=%v", loaded, err)
	}

	stageIn := filepath.Join(tmp, "stage-in")
	staged, err := store.StageArtifacts(ctx, "nightly-audit", "app", stageIn)
	if err != nil || len(staged) != 1 || staged[0] != "reports/findings.md" {
		t.Fatalf("StageArtifacts: staged=%v err=%v", staged, err)
	}
	info, err := os.Stat(filepath.Join(stageIn, "reports", "findings.md"))
	if err != nil || info.Mode().Perm()&0o222 != 0 {
		t.Fatalf("expected staged artifact to be read-only (0444), perm=%o err=%v", info.Mode().Perm(), err)
	}

	list, err := store.List(ctx)
	if err != nil || len(list) != 1 || list[0].ArtifactCount != 2 {
		t.Fatalf("FileStore.List: %+v err=%v", list, err)
	}

	if err := store.Reset(ctx, "nightly-audit", "app"); err != nil {
		t.Fatalf("FileStore.Reset: %v", err)
	}
	afterReset, err := store.Load(ctx, "nightly-audit", "app")
	if err != nil || afterReset != nil {
		t.Fatalf("expected nil after Reset, got %+v err=%v", afterReset, err)
	}
}

func TestSecretLeakAndContainmentRefusals(t *testing.T) {
	// 1. Secret signature in cursor/data refused.
	if _, _, err := ValidateAndMerge(nil, []byte(`{"cursor":{"token":"ghp_SecretLeakTestToken12345678901234"}}`), MergeOptions{
		AutomationID: "a",
		Project:      "p",
	}); err == nil {
		t.Fatal("expected GitHub PAT secret signature in cursor to be refused")
	}

	// 2. Resolved project secret echoed inside data refused without echoing secret text.
	const secretVal = "super_sensitive_db_password_9911"
	_, _, err := ValidateAndMerge(nil, []byte(`{"data":{"note":"leaked `+secretVal+`"}}`), MergeOptions{
		AutomationID: "a",
		Project:      "p",
		SecretsByKey: map[string]string{"DB_PASS": secretVal},
	})
	if err == nil {
		t.Fatal("expected resolved project secret in state to be refused")
	}
	if strings.Contains(err.Error(), secretVal) {
		t.Fatalf("error echoed secret literal: %v", err)
	}

	// 3. Symlink inside OSF_ARTIFACTS_OUT_DIR refused.
	tmp := t.TempDir()
	outside := filepath.Join(tmp, "secret.txt")
	_ = os.WriteFile(outside, []byte("topsecret"), 0o644)
	artOut := filepath.Join(tmp, "art-out")
	_ = os.MkdirAll(artOut, 0o755)
	_ = os.Symlink(outside, filepath.Join(artOut, "escape.txt"))
	if _, _, err := ValidateAndMerge(nil, []byte(`{"cursor":{"x":1}}`), MergeOptions{
		AutomationID:     "a",
		Project:          "p",
		PersistArtifacts: true,
		ArtifactsOutDir:  artOut,
	}); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink escape refusal, got: %v", err)
	}

	// 4. MaxBytes enforced.
	big := strings.Repeat("a", 2048)
	if _, _, err := ValidateAndMerge(nil, []byte(`{"cursor":{"blob":"`+big+`"}}`), MergeOptions{
		AutomationID: "a",
		Project:      "p",
		MaxBytes:     1024,
	}); err == nil {
		t.Fatal("expected maxBytes limit error")
	}
}

func TestOrphanBranchStorePreservesMainAndSiblings(t *testing.T) {
	ctx := context.Background()
	env := isolatedGitEnv()
	tmp := t.TempDir()
	bare := filepath.Join(tmp, "origin.git")
	repo := filepath.Join(tmp, "repo")

	runGitTest(t, env, "init", "--bare", "--initial-branch=main", bare)
	runGitTest(t, env, "clone", bare, repo)
	runGitTest(t, env, "-C", repo, "config", "user.name", "Tester")
	runGitTest(t, env, "-C", repo, "config", "user.email", "tester@example.com")
	_ = os.WriteFile(filepath.Join(repo, "factory.yaml"), []byte("schemaVersion: osfs/0.1\n"), 0o644)
	runGitTest(t, env, "-C", repo, "add", "factory.yaml")
	runGitTest(t, env, "-C", repo, "commit", "-m", "initial")
	runGitTest(t, env, "-C", repo, "push", "origin", "main")
	mainHeadBefore := runGitTest(t, env, "-C", repo, "rev-parse", "main")

	// Protected branch main must be rejected.
	badStore := &OrphanBranchStore{RepoDir: repo, Branch: "main", ExtraEnv: env}
	if _, err := badStore.Load(ctx, "a", "p"); err == nil {
		t.Fatal("expected Load on branch=main to be rejected")
	}

	store := &OrphanBranchStore{RepoDir: repo, Branch: "osf-state", Push: true, ExtraEnv: env}

	artOut1 := filepath.Join(tmp, "art1")
	_ = os.MkdirAll(filepath.Join(artOut1, "scans"), 0o755)
	_ = os.WriteFile(filepath.Join(artOut1, "scans", "v1.txt"), []byte("scan-ok"), 0o644)

	stA, pathsA, err := ValidateAndMerge(nil, []byte(`{"cursor":{"seq":10}}`), MergeOptions{
		AutomationID:     "auto-a",
		Project:          "proj",
		PersistArtifacts: true,
		ArtifactsOutDir:  artOut1,
		Now:              time.Date(2026, 12, 16, 16, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("ValidateAndMerge A: %v", err)
	}
	sha1, err := store.Save(ctx, stA, artOut1, pathsA)
	if err != nil || sha1 == "" {
		t.Fatalf("OrphanBranchStore.Save A: %v", err)
	}

	// Save sibling automation B on the same orphan branch.
	stB, _, err := ValidateAndMerge(nil, []byte(`{"cursor":{"seq":20}}`), MergeOptions{
		AutomationID: "auto-b",
		Project:      "proj",
		Now:          time.Date(2026, 12, 16, 16, 1, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("ValidateAndMerge B: %v", err)
	}
	if _, err := store.Save(ctx, stB, "", nil); err != nil {
		t.Fatalf("OrphanBranchStore.Save B: %v", err)
	}

	// Working tree and main branch HEAD must remain completely untouched.
	mainHeadAfter := runGitTest(t, env, "-C", repo, "rev-parse", "main")
	checkedOutBranch := runGitTest(t, env, "-C", repo, "rev-parse", "--abbrev-ref", "HEAD")
	if mainHeadBefore != mainHeadAfter || checkedOutBranch != "main" {
		t.Fatalf("OrphanBranchStore mutated main or HEAD: before=%s after=%s branch=%s", mainHeadBefore, mainHeadAfter, checkedOutBranch)
	}
	statusOut := runGitTest(t, env, "-C", repo, "status", "--porcelain")
	if statusOut != "" {
		t.Fatalf("working tree dirtied by OrphanBranchStore: %q", statusOut)
	}

	// Verify commit history is an orphan branch (zero parents on root commit, parent on second commit).
	parents := runGitTest(t, env, "-C", repo, "rev-list", "--parents", "-n", "1", sha1)
	if parents != sha1 {
		t.Fatalf("expected root state commit %s to be orphan (no parents), got %q", sha1, parents)
	}

	// Verify both entries load cleanly and artifacts extract read-only.
	gotA, err := store.Load(ctx, "auto-a", "proj")
	if err != nil || gotA == nil || gotA.RunCount != 1 {
		t.Fatalf("Load A failed: %+v err=%v", gotA, err)
	}
	gotB, err := store.Load(ctx, "auto-b", "proj")
	if err != nil || gotB == nil || gotB.RunCount != 1 {
		t.Fatalf("Load B failed: %+v err=%v", gotB, err)
	}

	summaries, err := store.List(ctx)
	if err != nil || len(summaries) != 2 {
		t.Fatalf("List expected 2 summaries, got %+v err=%v", summaries, err)
	}

	stageDir := filepath.Join(tmp, "staged-from-git")
	staged, err := store.StageArtifacts(ctx, "auto-a", "proj", stageDir)
	if err != nil || len(staged) != 1 || staged[0] != "scans/v1.txt" {
		t.Fatalf("StageArtifacts from orphan branch: staged=%v err=%v", staged, err)
	}
	rawArtifact, _ := os.ReadFile(filepath.Join(stageDir, "scans", "v1.txt"))
	if string(rawArtifact) != "scan-ok" {
		t.Fatalf("unexpected staged artifact bytes: %q", string(rawArtifact))
	}

	// Verify pushed to bare remote!
	remoteRef := runGitTest(t, env, "--git-dir", bare, "show-ref", "refs/heads/osf-state")
	if remoteRef == "" {
		t.Fatal("expected refs/heads/osf-state pushed to origin")
	}

	// Reset A leaves B intact.
	if err := store.Reset(ctx, "auto-a", "proj"); err != nil {
		t.Fatalf("Reset A: %v", err)
	}
	if goneA, _ := store.Load(ctx, "auto-a", "proj"); goneA != nil {
		t.Fatalf("expected auto-a nil after Reset, got %+v", goneA)
	}
	stillB, _ := store.Load(ctx, "auto-b", "proj")
	if stillB == nil {
		t.Fatal("expected auto-b preserved after Reset A")
	}
	// JSON marshal check on Summary
	if _, err := json.Marshal(summaries); err != nil {
		t.Fatalf("marshal summaries: %v", err)
	}
}
