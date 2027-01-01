package receipt

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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

func TestEncodeAndParseMarkerLatestAndContext(t *testing.T) {
	ts := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	r1 := &RunReceipt{
		GeneratedAt:  ts,
		AutomationID: "fix-issue",
		Branch:       "factory/fix-issue-7",
		HeadSHA:      "1111111111111111111111111111111111111111",
		Harness:      "codex",
		Attempt:      1,
		Checks: []CheckResult{
			{Name: "unit-tests", Passed: false},
		},
		ReceiptSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	r2 := &RunReceipt{
		GeneratedAt:  ts.Add(time.Minute),
		AutomationID: "fix-issue",
		Branch:       "factory/fix-issue-7",
		HeadSHA:      "2222222222222222222222222222222222222222",
		Harness:      "codex",
		Attempt:      2,
		Resumed:      true,
		Checks: []CheckResult{
			{Name: "unit-tests", Passed: true},
		},
		Review:        &ReviewResult{Harness: "claude-code", Adapter: "claude-code", Verdict: "REQUEST_CHANGES"},
		ReceiptSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}

	m1, err := EncodeMarker(r1)
	if err != nil {
		t.Fatalf("EncodeMarker r1: %v", err)
	}
	m2, err := EncodeMarker(r2)
	if err != nil {
		t.Fatalf("EncodeMarker r2: %v", err)
	}

	body := "## Why\nSome body\n\n" + m1 + "\n\nSome prose\n\n" + m2 + "\n"
	parsed, ok := ParseMarker(body)
	if !ok {
		t.Fatal("expected ParseMarker to succeed")
	}
	if parsed.Attempt != 2 || parsed.ChecksPassed != 1 || parsed.ChecksFailed != 0 || parsed.ReviewVerdict != "REQUEST_CHANGES" {
		t.Fatalf("unexpected parsed marker: %+v", parsed)
	}

	ctxText := FormatPriorContext(parsed, 42, "https://github.com/myorg/app/pull/42", []string{"Review (REQUEST_CHANGES): Add regression test"})
	if !strings.Contains(ctxText, "Existing Open PR: #42") ||
		!strings.Contains(ctxText, "Previous Attempt: #2") ||
		!strings.Contains(ctxText, "Add regression test") {
		t.Fatalf("unexpected FormatPriorContext output:\n%s", ctxText)
	}
}

func TestSendCallbackSignsPayloadHMAC(t *testing.T) {
	const secret = "callback-hmac-secret-123"
	var gotSig string
	var gotPayload CallbackPayload

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-OSF-Signature-256")
		body, _ := io.ReadAll(r.Body)
		if want := SignCallbackPayload(secret, body); gotSig != want {
			http.Error(w, "bad sig", http.StatusUnauthorized)
			return
		}
		_ = json.Unmarshal(body, &gotPayload)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	rec := &RunReceipt{
		AutomationID:  "fix-issue",
		Repo:          "myorg/app",
		Harness:       "codex",
		AgentDuration: 4200,
		Checks: []CheckResult{
			{Name: "test", Passed: true},
			{Name: "lint", Passed: false},
		},
		DraftPR:       &DraftPRReceipt{Number: 12},
		ReceiptSHA256: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
	}
	payload := BuildCallbackPayload(rec, "fix-issue:myorg/app#7", "check_failed")
	if err := SendCallback(context.Background(), srv.Client(), srv.URL, secret, payload); err != nil {
		t.Fatalf("SendCallback failed: %v", err)
	}
	if gotPayload.ItemKey != "fix-issue:myorg/app#7" || gotPayload.Outcome != "check_failed" || gotPayload.ChecksPassed != 1 || gotPayload.ChecksFailed != 1 || gotPayload.PRNumber != 12 {
		t.Fatalf("unexpected payload: %+v", gotPayload)
	}
}
