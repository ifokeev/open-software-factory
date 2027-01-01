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

// StateReceipt records cross-run persistent state metadata committed by the broker.
type StateReceipt struct {
	Store         string `json:"store"`
	StoreID       string `json:"storeId,omitempty"`
	Prefix        string `json:"prefix,omitempty"`
	Branch        string `json:"branch,omitempty"`
	Path          string `json:"path,omitempty"`
	CommitSHA     string `json:"commitSha,omitempty"`
	ArtifactCount int    `json:"artifactCount,omitempty"`
}

// EmbeddedMarker is the machine-readable JSON envelope embedded inside Draft PR bodies
// (`<!-- osf-receipt:v1 ... -->`) so resumed runs inspect prior attempts deterministically.
type EmbeddedMarker struct {
	Version       string    `json:"v"`
	Attempt       int       `json:"attempt"`
	AutomationID  string    `json:"automationId"`
	Branch        string    `json:"branch,omitempty"`
	HeadSHA       string    `json:"headSha,omitempty"`
	Harness       string    `json:"harness"`
	ReceiptSHA256 string    `json:"receiptSha256"`
	ChecksPassed  int       `json:"checksPassed"`
	ChecksFailed  int       `json:"checksFailed"`
	FailedChecks  []string  `json:"failedChecks,omitempty"`
	ReviewVerdict string    `json:"reviewVerdict,omitempty"`
	UpdatedAt     time.Time `json:"updatedAt"`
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
	Attempt       int             `json:"attempt,omitempty"`
	Resumed       bool            `json:"resumed,omitempty"`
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
	StateRef      *StateReceipt   `json:"stateRef,omitempty"`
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
	if r.Attempt > 1 || r.Resumed {
		b.WriteString(fmt.Sprintf("- **Attempt:** `%d` (resumed: `%t`)\n", maxInt(r.Attempt, 1), r.Resumed))
	}
	if r.StateRef != nil {
		b.WriteString(fmt.Sprintf("- **State:** `%s`", r.StateRef.Store))
		if r.StateRef.Branch != "" {
			b.WriteString(fmt.Sprintf(" (`%s`", r.StateRef.Branch))
			if r.StateRef.CommitSHA != "" {
				b.WriteString(fmt.Sprintf(" @ `%s`", shortHex(r.StateRef.CommitSHA, 12)))
			}
			b.WriteString(")")
		} else if r.StateRef.Path != "" {
			b.WriteString(fmt.Sprintf(" (`%s`)", r.StateRef.Path))
		}
		if r.StateRef.ArtifactCount > 0 {
			b.WriteString(fmt.Sprintf(" · %d artifact(s)", r.StateRef.ArtifactCount))
		}
		b.WriteString("\n")
	}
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

const (
	markerPrefix = "<!-- osf-receipt:v1 "
	markerSuffix = " -->"
)

// EncodeMarker serializes a compact HTML-comment receipt marker suitable for embedding in PR bodies.
func EncodeMarker(r *RunReceipt) (string, error) {
	if r == nil {
		return "", fmt.Errorf("nil receipt")
	}
	passed, failed, failedNames := countCheckOutcomes(r.Checks)
	verdict := ""
	if r.Review != nil {
		verdict = r.Review.Verdict
	}
	attempt := r.Attempt
	if attempt <= 0 {
		attempt = 1
	}
	updatedAt := r.GeneratedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	marker := EmbeddedMarker{
		Version:       "1",
		Attempt:       attempt,
		AutomationID:  r.AutomationID,
		Branch:        r.Branch,
		HeadSHA:       r.HeadSHA,
		Harness:       r.Harness,
		ReceiptSHA256: r.ReceiptSHA256,
		ChecksPassed:  passed,
		ChecksFailed:  failed,
		FailedChecks:  failedNames,
		ReviewVerdict: verdict,
		UpdatedAt:     updatedAt.UTC(),
	}
	raw, err := json.Marshal(marker)
	if err != nil {
		return "", fmt.Errorf("marshal marker: %w", err)
	}
	safe := strings.ReplaceAll(string(raw), "-->", "--\\u003e")
	return markerPrefix + safe + markerSuffix, nil
}

// ParseMarker extracts and parses the last `<!-- osf-receipt:v1 ... -->` marker from Markdown text.
func ParseMarker(markdown string) (*EmbeddedMarker, bool) {
	idx := strings.LastIndex(markdown, markerPrefix)
	if idx < 0 {
		return nil, false
	}
	rest := markdown[idx+len(markerPrefix):]
	endIdx := strings.Index(rest, markerSuffix)
	if endIdx < 0 {
		return nil, false
	}
	payload := strings.TrimSpace(rest[:endIdx])
	if payload == "" {
		return nil, false
	}
	var marker EmbeddedMarker
	if err := json.Unmarshal([]byte(payload), &marker); err != nil {
		return nil, false
	}
	return &marker, true
}

// FormatPriorContext renders a bounded summary of a prior resumed attempt and allowlisted reviewer comments.
func FormatPriorContext(marker *EmbeddedMarker, prNumber int, prURL string, feedback []string) string {
	if marker == nil && prNumber <= 0 && len(feedback) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n## Prior Attempt State (Resumed Branch)\n")
	if prNumber > 0 {
		if prURL != "" {
			b.WriteString(fmt.Sprintf("- Existing Open PR: #%d (%s)\n", prNumber, prURL))
		} else {
			b.WriteString(fmt.Sprintf("- Existing Open PR: #%d\n", prNumber))
		}
	}
	if marker != nil {
		b.WriteString(fmt.Sprintf("- Previous Attempt: #%d (harness `%s`, head `%s`, checks %d passed / %d failed)\n",
			marker.Attempt, marker.Harness, shortHex(marker.HeadSHA, 12), marker.ChecksPassed, marker.ChecksFailed))
		if len(marker.FailedChecks) > 0 {
			b.WriteString(fmt.Sprintf("- Failed Checks: %s\n", strings.Join(marker.FailedChecks, ", ")))
		}
		if marker.ReviewVerdict != "" {
			b.WriteString(fmt.Sprintf("- Prior Review Verdict: %s\n", marker.ReviewVerdict))
		}
		if marker.ReceiptSHA256 != "" {
			b.WriteString(fmt.Sprintf("- Prior Receipt SHA-256: %s\n", shortHex(marker.ReceiptSHA256, 16)))
		}
	}
	if len(feedback) > 0 {
		b.WriteString("\n### Allowlisted Reviewer Feedback\n")
		for _, item := range feedback {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				continue
			}
			b.WriteString("- ")
			b.WriteString(trimmed)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func countCheckOutcomes(checks []CheckResult) (passed, failed int, failedNames []string) {
	for _, c := range checks {
		if c.Passed {
			passed++
		} else {
			failed++
			failedNames = append(failedNames, c.Name)
		}
	}
	return passed, failed, failedNames
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func shortHex(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
