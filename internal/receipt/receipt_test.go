package receipt

import (
	"strings"
	"testing"
	"time"
)

func TestParseReviewVerdict(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Looks good.\nVERDICT: APPROVE", "APPROVE"},
		{"verdict: request_changes\nPlease fix null check.", "REQUEST_CHANGES"},
		{"Minor nit on naming.\nVerdict: comment", "COMMENT"},
		{"Just a note without explicit tag.", "COMMENT"},
		{"   ", "NONE"},
	}
	for _, tc := range cases {
		if got := ParseReviewVerdict(tc.in); got != tc.want {
			t.Fatalf("ParseReviewVerdict(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFinalizeScrubsSecretsAndIsDeterministic(t *testing.T) {
	ts := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	mk := func() *RunReceipt {
		return &RunReceipt{
			GeneratedAt:   ts,
			AutomationID:  "fix-issue",
			Project:       "payments",
			Repo:          "myorg/payments",
			Runtime:       "local",
			Harness:       "codex",
			Adapter:       "codex",
			TriggerType:   "webhook",
			ActorID:       2017148,
			SpecSHA256:    "abc123",
			PolicySHA256:  "def456",
			AgentExitCode: 0,
			Checks: []CheckResult{
				{
					Name:          "go test",
					Command:       "go test ./...",
					Required:      true,
					ExitCode:      0,
					Passed:        true,
					DurationMs:    412,
					OutputSnippet: "ok; leaked=super_secret_token_987",
				},
			},
			Review: &ReviewResult{
				Harness:    "claude-code",
				Adapter:    "claude-code",
				Verdict:    "APPROVE",
				Summary:    "VERDICT: APPROVE (checked super_secret_token_987)",
				DurationMs: 250,
			},
		}
	}

	r1 := mk()
	r2 := mk()
	secretMap := map[string]string{"DB_SECRET": "super_secret_token_987"}
	if err := r1.Finalize(secretMap); err != nil {
		t.Fatalf("Finalize r1: %v", err)
	}
	if err := r2.Finalize(secretMap); err != nil {
		t.Fatalf("Finalize r2: %v", err)
	}

	if r1.ReceiptSHA256 == "" || r1.ReceiptSHA256 != r2.ReceiptSHA256 {
		t.Fatalf("expected deterministic non-empty ReceiptSHA256, got %q vs %q", r1.ReceiptSHA256, r2.ReceiptSHA256)
	}
	if strings.Contains(r1.Checks[0].OutputSnippet, "super_secret_token_987") {
		t.Fatalf("check snippet leaked secret: %q", r1.Checks[0].OutputSnippet)
	}
	if strings.Contains(r1.Review.Summary, "super_secret_token_987") {
		t.Fatalf("review summary leaked secret: %q", r1.Review.Summary)
	}

	md := FormatMarkdown(r1)
	if !strings.Contains(md, "## Deterministic Verification Checks") ||
		!strings.Contains(md, "## Cross-Harness Review") ||
		!strings.Contains(md, r1.ReceiptSHA256) {
		t.Fatalf("unexpected Markdown rendering:\n%s", md)
	}
}
