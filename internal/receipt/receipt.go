package receipt

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/secrets"
)

const SchemaVersion = "osf-receipt/0.1"

var verdictPattern = regexp.MustCompile(`(?im)\bVERDICT\s*:\s*(APPROVE|COMMENT|REQUEST_CHANGES)\b`)

// CheckResult records the redacted outcome of a single deterministic post-agent check.
type CheckResult struct {
	Name          string `json:"name"`
	Command       string `json:"command"`
	Required      bool   `json:"required"`
	ExitCode      int    `json:"exitCode"`
	Passed        bool   `json:"passed"`
	DurationMs    int64  `json:"durationMs"`
	OutputSnippet string `json:"outputSnippet,omitempty"`
}

// ReviewResult records an optional read-only cross-harness review pass.
type ReviewResult struct {
	Harness    string `json:"harness"`
	Adapter    string `json:"adapter"`
	Model      string `json:"model,omitempty"`
	Verdict    string `json:"verdict"`
	Summary    string `json:"summary,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// DraftPRReceipt records any opened or reused Draft PR metadata.
type DraftPRReceipt struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	Reused bool   `json:"reused"`
}

// RunReceipt is the tamper-evident, secret-scrubbed provenance record of an `osf-run` execution.
type RunReceipt struct {
	SchemaVersion string          `json:"schemaVersion"`
	GeneratedAt   time.Time       `json:"generatedAt"`
	AutomationID  string          `json:"automationId"`
	Project       string          `json:"project"`
	Repo          string          `json:"repo"`
	Runtime       string          `json:"runtime"`
	Harness       string          `json:"harness"`
	Adapter       string          `json:"adapter"`
	Model         string          `json:"model,omitempty"`
	TriggerType   string          `json:"triggerType"`
	ActorID       int64           `json:"actorId"`
	DeliveryID    string          `json:"deliveryId,omitempty"`
	SpecSHA256    string          `json:"specSha256,omitempty"`
	PolicySHA256  string          `json:"policySha256,omitempty"`
	BaseSHA       string          `json:"baseSha,omitempty"`
	HeadSHA       string          `json:"headSha,omitempty"`
	Branch        string          `json:"branch,omitempty"`
	ChangedFiles  []string        `json:"changedFiles,omitempty"`
	AgentExitCode int             `json:"agentExitCode"`
	AgentDuration int64           `json:"agentDurationMs"`
	StagedSkills  []string        `json:"stagedSkills,omitempty"`
	SkippedSkills []string        `json:"skippedSkills,omitempty"`
	Checks        []CheckResult   `json:"checks,omitempty"`
	Review        *ReviewResult   `json:"review,omitempty"`
	DraftPR       *DraftPRReceipt `json:"draftPr,omitempty"`
	ReceiptSHA256 string          `json:"receiptSha256"`
}

// ParseReviewVerdict extracts APPROVE, COMMENT, or REQUEST_CHANGES from a reviewer summary.
func ParseReviewVerdict(summary string) string {
	m := verdictPattern.FindStringSubmatch(summary)
	if len(m) == 2 {
		return strings.ToUpper(m[1])
	}
	if strings.TrimSpace(summary) != "" {
		return "COMMENT"
	}
	return "NONE"
}

// Finalize scrubs any sensitive values from free-text fields and computes ReceiptSHA256.
func (r *RunReceipt) Finalize(secretsByKey map[string]string) error {
	if r == nil {
		return fmt.Errorf("nil receipt")
	}
	if r.SchemaVersion == "" {
		r.SchemaVersion = SchemaVersion
	}
	if r.GeneratedAt.IsZero() {
		r.GeneratedAt = time.Now().UTC()
	}

	if len(secretsByKey) > 0 {
		for i := range r.Checks {
			r.Checks[i].OutputSnippet = scrubString(r.Checks[i].OutputSnippet, secretsByKey)
		}
		if r.Review != nil {
			r.Review.Summary = scrubString(r.Review.Summary, secretsByKey)
		}
	}

	r.ReceiptSHA256 = ""
	raw, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("marshal receipt: %w", err)
	}
	sum := sha256.Sum256(raw)
	r.ReceiptSHA256 = hex.EncodeToString(sum[:])
	return nil
}

func scrubString(input string, secretsByKey map[string]string) string {
	if input == "" || len(secretsByKey) == 0 {
		return input
	}
	var buf strings.Builder
	w := secrets.NewRedactingWriter(&buf, secretsByKey)
	_, _ = w.Write([]byte(input))
	_ = w.Close()
	return buf.String()
}

// FormatMarkdown renders deterministic checks, cross-harness review, and provenance hashes.
func FormatMarkdown(r *RunReceipt) string {
	if r == nil {
		return ""
	}
	var b strings.Builder

	if len(r.Checks) > 0 {
		b.WriteString("## Deterministic Verification Checks\n")
		b.WriteString("| Check | Required | Status | Exit | Duration |\n")
		b.WriteString("| --- | --- | --- | --- | --- |\n")
		for _, c := range r.Checks {
			status := "PASS"
			if !c.Passed {
				status = "FAIL"
			}
			reqLabel := "yes"
			if !c.Required {
				reqLabel = "optional"
			}
			b.WriteString(fmt.Sprintf("| `%s` | %s | %s | `%d` | `%dms` |\n",
				strings.ReplaceAll(c.Name, "`", "'"), reqLabel, status, c.ExitCode, c.DurationMs))
		}
		b.WriteString("\n")
	}

	if r.Review != nil {
		b.WriteString("## Cross-Harness Review\n")
		b.WriteString(fmt.Sprintf("- **Reviewer:** `%s` (`%s`) — **Verdict:** `%s` (%dms)\n",
			r.Review.Harness, r.Review.Adapter, r.Review.Verdict, r.Review.DurationMs))
		if strings.TrimSpace(r.Review.Summary) != "" {
			b.WriteString("\n")
			b.WriteString(strings.TrimSpace(r.Review.Summary))
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("## Provenance\n")
	b.WriteString(fmt.Sprintf("- **Automation:** `%s` · **Runtime:** `%s` · **Harness:** `%s` (`%s`)\n",
		r.AutomationID, r.Runtime, r.Harness, r.Adapter))
	if r.SpecSHA256 != "" {
		b.WriteString(fmt.Sprintf("- **Spec SHA-256:** `%s`\n", r.SpecSHA256))
	}
	if r.PolicySHA256 != "" {
		b.WriteString(fmt.Sprintf("- **Policy SHA-256:** `%s`\n", r.PolicySHA256))
	}
	if r.ReceiptSHA256 != "" {
		b.WriteString(fmt.Sprintf("- **Receipt SHA-256:** `%s`\n", r.ReceiptSHA256))
	}
	return b.String()
}
