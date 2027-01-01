package receipt

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// CallbackPayload is the zero-secret execution telemetry reported to Cloudflare IngressGuardDO.
type CallbackPayload struct {
	AutomationID  string `json:"automationId"`
	Repo          string `json:"repo"`
	ItemKey       string `json:"itemKey"`
	Harness       string `json:"harness"`
	Outcome       string `json:"outcome"`
	ChecksPassed  int    `json:"checksPassed"`
	ChecksFailed  int    `json:"checksFailed"`
	ReviewVerdict string `json:"reviewVerdict,omitempty"`
	DurationMs    int64  `json:"durationMs"`
	PRNumber      int    `json:"prNumber,omitempty"`
	ReceiptSHA256 string `json:"receiptSha256,omitempty"`
}

// BuildCallbackPayload constructs a bounded non-secret telemetry payload from a RunReceipt.
func BuildCallbackPayload(r *RunReceipt, itemKey, outcome string) CallbackPayload {
	if r == nil {
		return CallbackPayload{ItemKey: itemKey, Outcome: outcome}
	}
	passed, failed, _ := countCheckOutcomes(r.Checks)
	verdict := ""
	if r.Review != nil {
		verdict = r.Review.Verdict
	}
	prNum := 0
	if r.DraftPR != nil {
		prNum = r.DraftPR.Number
	}
	return CallbackPayload{
		AutomationID:  r.AutomationID,
		Repo:          r.Repo,
		ItemKey:       itemKey,
		Harness:       r.Harness,
		Outcome:       outcome,
		ChecksPassed:  passed,
		ChecksFailed:  failed,
		ReviewVerdict: verdict,
		DurationMs:    r.AgentDuration,
		PRNumber:      prNum,
		ReceiptSHA256: r.ReceiptSHA256,
	}
}

// SignCallbackPayload signs raw JSON bytes with HMAC-SHA256 formatted as `sha256=<hex>`.
func SignCallbackPayload(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// SendCallback posts a signed non-secret receipt summary to callbackURL (`POST /callbacks/receipt`).
func SendCallback(ctx context.Context, client *http.Client, callbackURL, secret string, payload CallbackPayload) error {
	if strings.TrimSpace(callbackURL) == "" {
		return fmt.Errorf("callback URL is required")
	}
	if strings.TrimSpace(secret) == "" {
		return fmt.Errorf("callback secret is required")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal callback payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, callbackURL, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("create callback request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OSF-Signature-256", SignCallbackPayload(secret, raw))

	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("post receipt callback: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("receipt callback HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return nil
}
