package main

import (
	"strings"
	"testing"
	"time"

	"github.com/ifokeev/open-software-factory/internal/githubapp"
	"github.com/ifokeev/open-software-factory/internal/receipt"
	"github.com/ifokeev/open-software-factory/internal/spec"
)

func TestResolveWorkingBranchDeterministicAndSafe(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

	// Resumes factory/* PR head when event targets existing PR.
	if got := resolveWorkingBranch("factory/", "fix-issue", "", &githubapp.VerifiedEvent{
		IsPR:       true,
		ItemNumber: 12,
		HeadRef:    "factory/fix-issue-9",
	}, now); got != "factory/fix-issue-9" {
		t.Fatalf("expected existing PR headRef, got %q", got)
	}

	// Deterministic issue branch (no random timestamp suffix).
	if got := resolveWorkingBranch("factory/", "fix-issue", "", &githubapp.VerifiedEvent{
		ItemNumber: 42,
	}, now); got != "factory/fix-issue-42" {
		t.Fatalf("expected factory/fix-issue-42, got %q", got)
	}

	// Deterministic generic externalId branch.
	if got := resolveWorkingBranch("factory/", "triage", "SENTRY-123", nil, now); got != "factory/triage-SENTRY-123" {
		t.Fatalf("expected factory/triage-SENTRY-123, got %q", got)
	}

	// Cron without issue or externalId gets timestamped branch.
	cronBranch := resolveWorkingBranch("factory/", "nightly", "", nil, now)
	if !strings.HasPrefix(cronBranch, "factory/nightly-0-") {
		t.Fatalf("unexpected cron branch %q", cronBranch)
	}
}

func TestComputeWorkItemKeyParity(t *testing.T) {
	cases := []struct {
		auto, repo, trigType, src, ext string
		num                            int
		want                           string
	}{
		{"fix-issue", "org/app", "webhook", "github", "", 15, "fix-issue:org/app#15"},
		{"triage", "org/app", "webhook", "sentry", "ISSUE-99", 0, "triage:org/app:ISSUE-99"},
		{"nightly", "org/app", "cron", "", "", 0, "nightly:org/app:cron"},
		{"deploy", "org/app", "webhook", "vercel", "", 0, "deploy:org/app:webhook:vercel"},
		{"manual-job", "org/app", "manual", "", "", 0, "manual-job:org/app:manual"},
	}
	for _, tc := range cases {
		if got := computeWorkItemKey(tc.auto, tc.repo, tc.trigType, tc.src, tc.ext, tc.num); got != tc.want {
			t.Fatalf("computeWorkItemKey(%+v) = %q, want %q", tc, got, tc.want)
		}
	}
}

func TestBuildPRBodyEmbedsParseableReceiptMarker(t *testing.T) {
	rec := &receipt.RunReceipt{
		GeneratedAt:   time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC),
		AutomationID:  "fix-issue",
		Branch:        "factory/fix-issue-7",
		HeadSHA:       "deadbeef",
		Harness:       "codex",
		Attempt:       2,
		Resumed:       true,
		ReceiptSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	body := buildPRBody(
		&spec.DispatchPlan{AutomationID: "fix-issue"},
		&githubapp.VerifiedEvent{ItemNumber: 7},
		"deadbeef",
		[]string{"README.md"},
		"Updated docs",
		rec,
	)
	marker, ok := receipt.ParseMarker(body)
	if !ok || marker.Attempt != 2 || marker.AutomationID != "fix-issue" {
		t.Fatalf("expected parseable marker from PR body, got ok=%v marker=%+v\nbody:\n%s", ok, marker, body)
	}
}
