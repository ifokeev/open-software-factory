package secrets

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"
	"sync"
)

type secretVariant struct {
	needle      string
	replacement string
}

// RedactingWriter wraps an io.Writer and scrubs plaintext, base64, and URL-encoded
// representations of registered secret values—even when split across write chunk boundaries.
type RedactingWriter struct {
	mu       sync.Mutex
	dst      io.Writer
	variants []secretVariant
	maxLen   int
	buf      string
}

// NewRedactingWriter constructs a RedactingWriter for the given key -> plaintext secret map.
func NewRedactingWriter(dst io.Writer, secretsByKey map[string]string) *RedactingWriter {
	var variants []secretVariant
	seen := make(map[string]struct{})
	maxLen := 0

	// Sort keys for deterministic replacement precedence.
	keys := make([]string, 0, len(secretsByKey))
	for k := range secretsByKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, key := range keys {
		val := secretsByKey[key]
		if len(val) < 3 {
			continue
		}
		repl := fmt.Sprintf("[REDACTED:%s]", key)
		candidates := []string{
			val,
			base64.StdEncoding.EncodeToString([]byte(val)),
			base64.RawStdEncoding.EncodeToString([]byte(val)),
			url.QueryEscape(val),
		}
		for _, c := range candidates {
			if len(c) < 3 {
				continue
			}
			if _, ok := seen[c]; ok {
				continue
			}
			seen[c] = struct{}{}
			variants = append(variants, secretVariant{needle: c, replacement: repl})
			if len(c) > maxLen {
				maxLen = len(c)
			}
		}
	}

	// Longest needles first so full tokens match before substrings.
	sort.Slice(variants, func(i, j int) bool {
		if len(variants[i].needle) != len(variants[j].needle) {
			return len(variants[i].needle) > len(variants[j].needle)
		}
		return variants[i].needle < variants[j].needle
	})

	return &RedactingWriter{
		dst:      dst,
		variants: variants,
		maxLen:   maxLen,
	}
}

// Write scrubs incoming bytes while retaining up to maxLen-1 trailing bytes across chunk boundaries.
func (w *RedactingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if len(w.variants) == 0 {
		return w.dst.Write(p)
	}

	w.buf += string(p)
	w.buf = w.scrubString(w.buf)

	keep := w.maxLen - 1
	if keep < 0 {
		keep = 0
	}
	if len(w.buf) > keep {
		emit := w.buf[:len(w.buf)-keep]
		w.buf = w.buf[len(w.buf)-keep:]
		if _, err := io.WriteString(w.dst, emit); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// Close flushes any remaining buffered bytes after final redaction.
func (w *RedactingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.buf == "" {
		return nil
	}
	out := w.scrubString(w.buf)
	w.buf = ""
	_, err := io.WriteString(w.dst, out)
	return err
}

func (w *RedactingWriter) scrubString(s string) string {
	for _, v := range w.variants {
		s = strings.ReplaceAll(s, v.needle, v.replacement)
	}
	return s
}

// EmitGitHubActionsMasks writes `::add-mask::` commands for plaintext & base64 variants
// when running inside GitHub Actions (GITHUB_ACTIONS=true).
func EmitGitHubActionsMasks(out io.Writer, secretsByKey map[string]string) {
	keys := make([]string, 0, len(secretsByKey))
	for k := range secretsByKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		val := secretsByKey[k]
		if val == "" {
			continue
		}
		for _, line := range strings.Split(val, "\n") {
			if line != "" {
				_, _ = fmt.Fprintf(out, "::add-mask::%s\n", line)
			}
		}
		b64 := base64.StdEncoding.EncodeToString([]byte(val))
		_, _ = fmt.Fprintf(out, "::add-mask::%s\n", b64)
	}
}
