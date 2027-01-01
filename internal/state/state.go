package state

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ifokeev/open-software-factory/internal/secrets"
)

const (
	SchemaVersion           = "osf-state/0.1"
	DefaultBranch           = "osf-state"
	DefaultMaxBytes         = 64 * 1024
	DefaultArtifactMaxBytes = 1024 * 1024
	MaxSummaryChars         = 240
	maxTextScanBytes        = 512 * 1024
)

// ArtifactRef records a validated saved file path, integrity digest, and summary across runs.
type ArtifactRef struct {
	Name        string    `json:"name,omitempty"`
	Path        string    `json:"path"`
	Scope       string    `json:"scope,omitempty"` // "artifact" | "repo"
	SHA256      string    `json:"sha256,omitempty"`
	SizeBytes   int64     `json:"sizeBytes,omitempty"`
	MediaType   string    `json:"mediaType,omitempty"`
	Summary     string    `json:"summary,omitempty"`
	CreatedAt   time.Time `json:"createdAt,omitempty"`
	DownloadURL string    `json:"downloadUrl,omitempty"` // ephemeral presigned GET URL; stripped before save
}

var crockfordEncoding = base32.NewEncoding("0123456789abcdefghjkmnpqrstvwxyz").WithPadding(base32.NoPadding)

// GeneratePrivateShareKey builds a collision-proof, path-private object key using 16 random bytes
// encoded in lowercase Crockford base32 (`<prefix>/<26-char-id>/<basename>`).
func GeneratePrivateShareKey(prefix, filename string) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate random share id: %w", err)
	}
	base := path.Base(strings.ReplaceAll(strings.TrimSpace(filename), "\\", "/"))
	if base == "" || base == "." || base == "/" || base == ".." {
		base = "artifact"
	}
	cleanPrefix := strings.Trim(strings.ReplaceAll(strings.TrimSpace(prefix), "\\", "/"), "/")
	id := crockfordEncoding.EncodeToString(raw[:])
	if cleanPrefix == "" {
		return id + "/" + base, nil
	}
	return cleanPrefix + "/" + id + "/" + base, nil
}

// AutomationState is the broker-verified, secret-free cross-run JSON envelope persisted for an automation.
type AutomationState struct {
	SchemaVersion     string         `json:"schemaVersion"`
	AutomationID      string         `json:"automationId"`
	Project           string         `json:"project"`
	RunCount          int            `json:"runCount"`
	UpdatedAt         time.Time      `json:"updatedAt"`
	LastReceiptSHA256 string         `json:"lastReceiptSha256,omitempty"`
	Cursor            map[string]any `json:"cursor,omitempty"`
	Artifacts         []ArtifactRef  `json:"artifacts,omitempty"`
	Data              map[string]any `json:"data,omitempty"`
}

// StateSummary summarizes one persisted automation state entry for CLI inspection.
type StateSummary struct {
	AutomationID      string    `json:"automationId"`
	Project           string    `json:"project"`
	RunCount          int       `json:"runCount"`
	UpdatedAt         time.Time `json:"updatedAt"`
	ArtifactCount     int       `json:"artifactCount"`
	CursorKeys        []string  `json:"cursorKeys,omitempty"`
	LastReceiptSHA256 string    `json:"lastReceiptSha256,omitempty"`
}

// MergeOptions configures broker validation and persistence when merging agent outputs.
type MergeOptions struct {
	AutomationID     string
	Project          string
	ReceiptSHA256    string
	MaxBytes         int
	PersistArtifacts bool
	ArtifactMaxBytes int
	ArtifactsOutDir  string
	SecretsByKey     map[string]string
	Now              time.Time
}

type agentStateProposal struct {
	Cursor    map[string]any `json:"cursor,omitempty"`
	Artifacts []ArtifactRef  `json:"artifacts,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
}

// ValidateRelativePath ensures an artifact path stays safely relative inside its root directory.
func ValidateRelativePath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("artifact path must be non-empty")
	}
	if strings.ContainsRune(trimmed, '\x00') {
		return "", fmt.Errorf("artifact path contains null byte")
	}
	normalized := strings.ReplaceAll(trimmed, "\\", "/")
	if strings.HasPrefix(normalized, "/") || strings.HasPrefix(normalized, "-") {
		return "", fmt.Errorf("artifact path %q must be a safe relative path", raw)
	}
	// Reject Windows drive letter prefixes such as C:...
	if len(normalized) >= 2 && ((normalized[0] >= 'a' && normalized[0] <= 'z') || (normalized[0] >= 'A' && normalized[0] <= 'Z')) && normalized[1] == ':' {
		return "", fmt.Errorf("artifact path %q cannot include drive prefix", raw)
	}
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", fmt.Errorf("artifact path %q cannot contain '..' traversal segments", raw)
		}
	}
	cleaned := path.Clean(normalized)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("artifact path %q escapes containment root", raw)
	}
	lower := strings.ToLower(cleaned)
	if lower == ".git" || strings.HasPrefix(lower, ".git/") ||
		lower == ".github/workflows" || strings.HasPrefix(lower, ".github/workflows/") ||
		lower == "etc/osf" || strings.HasPrefix(lower, "etc/osf/") {
		return "", fmt.Errorf("artifact path %q targets protected control directory", raw)
	}
	return cleaned, nil
}

// ValidateAndMerge validates proposed OSF_STATE_OUT JSON + staged artifact files, enforces size and
// path containment, refuses any detected secrets, and returns the merged canonical state and validated
// relative artifact paths to persist.
func ValidateAndMerge(prev *AutomationState, rawOut []byte, opts MergeOptions) (*AutomationState, []string, error) {
	if err := validateIdentifier("automationId", opts.AutomationID); err != nil {
		return nil, nil, err
	}
	if err := validateIdentifier("project", opts.Project); err != nil {
		return nil, nil, err
	}

	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	artifactMaxBytes := opts.ArtifactMaxBytes
	if artifactMaxBytes <= 0 {
		artifactMaxBytes = DefaultArtifactMaxBytes
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	if len(rawOut) > maxBytes {
		return nil, nil, fmt.Errorf("state output exceeds maxBytes (%d > %d)", len(rawOut), maxBytes)
	}

	next := &AutomationState{
		SchemaVersion:     SchemaVersion,
		AutomationID:      opts.AutomationID,
		Project:           opts.Project,
		UpdatedAt:         now.UTC(),
		LastReceiptSHA256: opts.ReceiptSHA256,
	}
	if prev != nil {
		next.RunCount = prev.RunCount
		next.Cursor = cloneMap(prev.Cursor)
		next.Artifacts = append([]ArtifactRef(nil), prev.Artifacts...)
		next.Data = cloneMap(prev.Data)
	}
	for i := range next.Artifacts {
		next.Artifacts[i].DownloadURL = ""
	}
	next.RunCount++

	trimmedOut := strings.TrimSpace(string(rawOut))
	if trimmedOut != "" {
		var prop agentStateProposal
		if err := json.Unmarshal([]byte(trimmedOut), &prop); err != nil {
			return nil, nil, fmt.Errorf("parse state output JSON: %w", err)
		}
		if prop.Cursor != nil {
			next.Cursor = prop.Cursor
		}
		if prop.Data != nil {
			next.Data = prop.Data
		}
		if prop.Artifacts != nil {
			validated := make([]ArtifactRef, 0, len(prop.Artifacts))
			for _, a := range prop.Artifacts {
				cleanPath, err := ValidateRelativePath(a.Path)
				if err != nil {
					return nil, nil, err
				}
				scope := strings.TrimSpace(a.Scope)
				if scope == "" {
					scope = "repo"
				}
				if scope != "artifact" && scope != "repo" {
					return nil, nil, fmt.Errorf("invalid artifact scope %q for %q (expected artifact or repo)", scope, cleanPath)
				}
				name := strings.TrimSpace(a.Name)
				if name == "" {
					name = path.Base(cleanPath)
				}
				validated = append(validated, ArtifactRef{
					Name:      name,
					Path:      cleanPath,
					Scope:     scope,
					SHA256:    a.SHA256,
					SizeBytes: a.SizeBytes,
					MediaType: strings.TrimSpace(a.MediaType),
					Summary:   truncateText(strings.TrimSpace(a.Summary), MaxSummaryChars),
					CreatedAt: a.CreatedAt,
				})
			}
			next.Artifacts = validated
		}
	}

	var persistPaths []string
	if opts.PersistArtifacts && strings.TrimSpace(opts.ArtifactsOutDir) != "" {
		discovered, paths, err := collectValidatedArtifacts(opts.ArtifactsOutDir, artifactMaxBytes, opts.SecretsByKey, now.UTC())
		if err != nil {
			return nil, nil, err
		}
		persistPaths = paths
		if len(discovered) > 0 {
			next.Artifacts = mergeArtifactRefs(next.Artifacts, discovered)
		}
	}

	if err := checkMapForSuspiciousLiterals("cursor", next.Cursor); err != nil {
		return nil, nil, err
	}
	if err := checkMapForSuspiciousLiterals("data", next.Data); err != nil {
		return nil, nil, err
	}
	// Strip ephemeral presigned URLs so expired query signatures never persist in remote state.
	for i := range next.Artifacts {
		next.Artifacts[i].DownloadURL = ""
	}

	// Refuse persisting any plaintext secret or credential signature inside the serialized JSON envelope.
	encoded, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return nil, nil, fmt.Errorf("marshal state JSON: %w", err)
	}
	if len(encoded)+1 > maxBytes {
		return nil, nil, fmt.Errorf("merged state exceeds maxBytes (%d > %d)", len(encoded)+1, maxBytes)
	}
	if err := scanBytesForSecrets("state output JSON", encoded, opts.SecretsByKey); err != nil {
		return nil, nil, err
	}

	return next, persistPaths, nil
}

func collectValidatedArtifacts(root string, maxTotalBytes int, secretsByKey map[string]string, now time.Time) ([]ArtifactRef, []string, error) {
	info, err := os.Stat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("stat artifacts out dir: %w", err)
	}
	if !info.IsDir() {
		return nil, nil, fmt.Errorf("artifacts out path is not a directory")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve artifacts out dir: %w", err)
	}

	var refs []ArtifactRef
	var paths []string
	var totalBytes int64

	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("security policy denied: symlink not allowed inside artifacts output dir (%s)", d.Name())
		}
		if p == root {
			return nil
		}
		resolvedPath, err := filepath.EvalSymlinks(p)
		if err != nil {
			return fmt.Errorf("resolve artifact path %s: %w", d.Name(), err)
		}
		relToRoot, err := filepath.Rel(resolvedRoot, resolvedPath)
		if err != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
			return fmt.Errorf("security policy denied: artifact path %q escapes artifacts directory", d.Name())
		}
		if d.IsDir() {
			return nil
		}

		cleanRel, err := ValidateRelativePath(filepath.ToSlash(relToRoot))
		if err != nil {
			return err
		}
		fInfo, err := d.Info()
		if err != nil {
			return err
		}
		totalBytes += fInfo.Size()
		if totalBytes > int64(maxTotalBytes) {
			return fmt.Errorf("staged artifacts exceed artifactMaxBytes (%d > %d)", totalBytes, maxTotalBytes)
		}

		raw, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("read artifact %q: %w", cleanRel, err)
		}
		if len(raw) <= maxTextScanBytes && utf8.Valid(raw) {
			if err := scanBytesForSecrets("artifact "+cleanRel, raw, secretsByKey); err != nil {
				return err
			}
		}

		sum := sha256.Sum256(raw)
		mediaType := http.DetectContentType(raw)
		if idx := strings.IndexByte(mediaType, ';'); idx >= 0 {
			mediaType = strings.TrimSpace(mediaType[:idx])
		}

		refs = append(refs, ArtifactRef{
			Name:      path.Base(cleanRel),
			Path:      cleanRel,
			Scope:     "artifact",
			SHA256:    hex.EncodeToString(sum[:]),
			SizeBytes: int64(len(raw)),
			MediaType: mediaType,
			CreatedAt: now,
		})
		paths = append(paths, cleanRel)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	sort.Slice(refs, func(i, j int) bool { return refs[i].Path < refs[j].Path })
	sort.Strings(paths)
	return refs, paths, nil
}

func mergeArtifactRefs(existing, discovered []ArtifactRef) []ArtifactRef {
	byKey := make(map[string]ArtifactRef, len(existing)+len(discovered))
	order := make([]string, 0, len(existing)+len(discovered))
	for _, a := range existing {
		k := a.Scope + ":" + a.Path
		if _, seen := byKey[k]; !seen {
			order = append(order, k)
		}
		byKey[k] = a
	}
	for _, d := range discovered {
		k := d.Scope + ":" + d.Path
		if prev, seen := byKey[k]; seen {
			if d.Name == "" {
				d.Name = prev.Name
			}
			if d.Summary == "" {
				d.Summary = prev.Summary
			}
		} else {
			order = append(order, k)
		}
		byKey[k] = d
	}
	out := make([]ArtifactRef, 0, len(order))
	for _, k := range order {
		out = append(out, byKey[k])
	}
	return out
}

func checkMapForSuspiciousLiterals(prefix string, m map[string]any) error {
	for k, v := range m {
		nextPath := prefix + "." + k
		switch typed := v.(type) {
		case map[string]any:
			if err := checkMapForSuspiciousLiterals(nextPath, typed); err != nil {
				return err
			}
		case []any:
			for i, item := range typed {
				if sub, ok := item.(map[string]any); ok {
					if err := checkMapForSuspiciousLiterals(fmt.Sprintf("%s[%d]", nextPath, i), sub); err != nil {
						return err
					}
				} else if s, ok := item.(string); ok {
					if secrets.ContainsSecretSignature(s) {
						return fmt.Errorf("security policy denied: secret pattern detected in %s[%d]", nextPath, i)
					}
				}
			}
		case string:
			if secrets.IsSuspiciousKeyValue(k, typed) || secrets.ContainsSecretSignature(typed) {
				return fmt.Errorf("security policy denied: potential plaintext credential detected at %s", nextPath)
			}
		}
	}
	return nil
}

func scanBytesForSecrets(contextLabel string, raw []byte, secretsByKey map[string]string) error {
	if secrets.ContainsSecretSignature(string(raw)) {
		return fmt.Errorf("security policy denied: credential signature detected in %s; refusing to persist state", contextLabel)
	}
	if len(secretsByKey) > 0 {
		var buf strings.Builder
		w := secrets.NewRedactingWriter(&buf, secretsByKey)
		_, _ = w.Write(raw)
		_ = w.Close()
		if buf.String() != string(raw) {
			return fmt.Errorf("security policy denied: resolved secret material detected in %s; refusing to persist state", contextLabel)
		}
	}
	return nil
}

// FormatPromptContext renders a concise cross-run state summary and file contract for the coding agent.
func FormatPromptContext(
	st *AutomationState,
	stateInPath, stateOutPath, artifactsInDir, artifactsOutDir string,
	persistArtifacts bool,
) string {
	var b strings.Builder
	b.WriteString("\n\n## Persistent Automation State (Cross-Run)\n")
	b.WriteString("- Never store secrets, API keys, or tokens in state or artifacts (the broker scans and rejects secret leaks).\n")
	b.WriteString(fmt.Sprintf("- Read previous state (read-only) from `$OSF_STATE_IN` (`%s`).\n", stateInPath))
	b.WriteString(fmt.Sprintf("- Write updated JSON state (`{\"cursor\": {...}, \"artifacts\": [...], \"data\": {...}}`) to `$OSF_STATE_OUT` (`%s`).\n", stateOutPath))
	if persistArtifacts {
		b.WriteString(fmt.Sprintf("- Prior persisted artifacts are staged read-only in `$OSF_ARTIFACTS_IN_DIR` (`%s`); write new files to persist under `$OSF_ARTIFACTS_OUT_DIR` (`%s`).\n", artifactsInDir, artifactsOutDir))
	}

	if st == nil {
		b.WriteString("- Current Run Count: `0` (no previous state persisted yet).\n")
		return b.String()
	}

	b.WriteString(fmt.Sprintf("- Previous Run Count: `%d` (updated `%s`)\n", st.RunCount, st.UpdatedAt.UTC().Format(time.RFC3339)))
	if len(st.Cursor) > 0 {
		if rawCur, err := json.Marshal(st.Cursor); err == nil {
			b.WriteString(fmt.Sprintf("- Current Cursor: `%s`\n", truncateText(string(rawCur), 600)))
		}
	}
	if len(st.Artifacts) > 0 {
		b.WriteString(fmt.Sprintf("- Saved Artifacts (%d):\n", len(st.Artifacts)))
		limit := len(st.Artifacts)
		if limit > 15 {
			limit = 15
		}
		for _, a := range st.Artifacts[:limit] {
			line := fmt.Sprintf("  - `%s` (%s)", a.Path, a.Scope)
			if a.Summary != "" {
				line += ": " + a.Summary
			}
			b.WriteString(line + "\n")
		}
		if len(st.Artifacts) > limit {
			b.WriteString(fmt.Sprintf("  - ... and %d more (see `$OSF_STATE_IN`)\n", len(st.Artifacts)-limit))
		}
	}
	if len(st.Data) > 0 {
		if rawData, err := json.Marshal(st.Data); err == nil {
			b.WriteString(fmt.Sprintf("- Saved Data Preview: `%s`\n", truncateText(string(rawData), 400)))
		}
	}
	return b.String()
}

func validateIdentifier(label, val string) error {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" || strings.Contains(trimmed, "/") || strings.Contains(trimmed, "\\") || strings.Contains(trimmed, "..") || strings.ContainsRune(trimmed, '\x00') {
		return fmt.Errorf("invalid %s %q", label, val)
	}
	return nil
}

func cloneMap(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func truncateText(s string, maxChars int) string {
	if maxChars <= 0 || len(s) <= maxChars {
		return s
	}
	if maxChars <= 3 {
		return s[:maxChars]
	}
	return s[:maxChars-3] + "..."
}

func summarizeState(st *AutomationState) StateSummary {
	keys := make([]string, 0, len(st.Cursor))
	for k := range st.Cursor {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return StateSummary{
		AutomationID:      st.AutomationID,
		Project:           st.Project,
		RunCount:          st.RunCount,
		UpdatedAt:         st.UpdatedAt,
		ArtifactCount:     len(st.Artifacts),
		CursorKeys:        keys,
		LastReceiptSHA256: st.LastReceiptSHA256,
	}
}
