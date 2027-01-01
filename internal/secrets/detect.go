package secrets

import (
	"regexp"
	"strings"
)

var (
	// High-confidence token signatures matching known secret formats.
	tokenLeakPatterns = []*regexp.Regexp{
		regexp.MustCompile(`ops_eyJ[A-Za-z0-9_-]{10,}`),
		regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`),
		regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`),
		regexp.MustCompile(`sk-[A-Za-z0-9_-]{20,}`),
		regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]{20,}`),
		regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
		regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`),
		regexp.MustCompile(`-----BEGIN [A-Z0-9 ]+PRIVATE KEY-----`),
	}

	envIdentifierPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,}$`)
	placeholderPattern   = regexp.MustCompile(`^(<[^>]+>|redacted|\*+|x+|example|placeholder|changeme|none|null)$`)

	sensitiveKeyNames = map[string]bool{
		"token":          true,
		"apikey":         true,
		"api_key":        true,
		"password":       true,
		"passwd":         true,
		"secret":         true,
		"privatekey":     true,
		"private_key":    true,
		"webhooksecret":  true,
		"webhook_secret": true,
		"accesstoken":    true,
		"access_token":   true,
		"clientsecret":   true,
		"client_secret":  true,
	}
)

// ContainsSecretSignature reports whether text matches any high-confidence credential or private-key pattern.
func ContainsSecretSignature(text string) bool {
	for _, pat := range tokenLeakPatterns {
		if pat.MatchString(text) {
			return true
		}
	}
	return false
}

// IsSuspiciousKeyValue reports whether a key/value pair looks like a hardcoded credential literal.
func IsSuspiciousKeyValue(key, value string) bool {
	if !sensitiveKeyNames[strings.ToLower(strings.TrimSpace(key))] {
		return false
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || len(trimmed) < 6 {
		return false
	}
	if strings.Contains(trimmed, "://") || strings.Contains(trimmed, "${{") || strings.HasPrefix(trimmed, "ENC[") {
		return false
	}
	if envIdentifierPattern.MatchString(trimmed) {
		return false
	}
	if placeholderPattern.MatchString(strings.ToLower(trimmed)) {
		return false
	}
	return true
}
