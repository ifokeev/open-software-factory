package doctor

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ifokeev/open-software-factory/internal/secrets"
	"github.com/ifokeev/open-software-factory/internal/spec"
	"gopkg.in/yaml.v3"
)

// ScanSecrets performs a read-only, value-free scan of factory YAML, Markdown frontmatter,
// and workflow specs to catch plaintext credentials before commit.
// Findings intentionally omit any matched literal value.
func ScanSecrets(rootDir string) []Finding {
	files := collectScanFiles(rootDir)
	var findings []Finding
	filesScanned := 0

	for _, rel := range files {
		full := filepath.Join(rootDir, filepath.FromSlash(rel))
		rawBytes, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		filesScanned++
		text := string(rawBytes)

		// Reject disallowed file extensions inside secrets/ or artifacts/ (e.g. .env, .pem, .key, .json).
		if strings.HasPrefix(rel, "secrets/") && !strings.HasSuffix(rel, ".enc.yaml") &&
			filepath.Ext(rel) != ".yaml" && filepath.Base(rel) != "README.md" && filepath.Base(rel) != ".gitkeep" {
			findings = append(findings, Finding{
				Scope:       ScopeSecrets,
				Check:       "secrets.disallowed_file",
				Status:      StatusFail,
				File:        rel,
				Message:     "unexpected file type in secrets/ directory (risk of unencrypted credentials)",
				Remediation: "Remove plaintext files from secrets/ and configure <provider>.yaml or SOPS *.enc.yaml instead.",
			})
		}
		if strings.HasPrefix(rel, "artifacts/") &&
			filepath.Ext(rel) != ".yaml" && filepath.Base(rel) != "README.md" && filepath.Base(rel) != ".gitkeep" {
			findings = append(findings, Finding{
				Scope:       ScopeSecrets,
				Check:       "secrets.disallowed_file",
				Status:      StatusFail,
				File:        rel,
				Message:     "unexpected file type in artifacts/ directory (only declarative <store>.yaml files allowed)",
				Remediation: "Remove raw binaries or credentials from artifacts/ and store artifacts via external backends instead.",
			})
		}

		// 1. Line-by-line signature scan (without ever copying the matched secret text).
		for idx, line := range strings.Split(text, "\n") {
			if secrets.ContainsSecretSignature(line) {
				findings = append(findings, Finding{
					Scope:       ScopeSecrets,
					Check:       "secrets.token_signature",
					Status:      StatusFail,
					File:        rel,
					Line:        idx + 1,
					Message:     "high-confidence plaintext token or private key block detected",
					Remediation: "Revoke the exposed credential, move it to your secret vault, and reference it with <provider>://<path>.",
				})
			}
		}

		// 2. Structural YAML AST scan for suspicious literal scalars on sensitive key names.
		switch {
		case strings.HasPrefix(rel, "secrets/") && strings.HasSuffix(rel, ".enc.yaml"):
			findings = append(findings, scanSOPSEncryptedFile(rel, rawBytes)...)
		case strings.HasPrefix(rel, "automations/") && strings.HasSuffix(rel, ".md"):
			if fm, _, fmErr := spec.ParseFrontmatter(text); fmErr == nil {
				findings = append(findings, scanYAMLKeys(rel, []byte(fm))...)
			}
		case filepath.Ext(rel) == ".yaml" || filepath.Ext(rel) == ".yml":
			findings = append(findings, scanYAMLKeys(rel, rawBytes)...)
		}
	}

	if len(findings) == 0 {
		findings = append(findings, Finding{
			Scope:   ScopeSecrets,
			Check:   "secrets.scan",
			Status:  StatusPass,
			Message: fmt.Sprintf("Scanned %d factory config files; zero plaintext credentials or unencrypted SOPS leaves found.", filesScanned),
		})
	}
	return findings
}

func collectScanFiles(rootDir string) []string {
	var out []string
	checkAdd := func(rel string) {
		p := filepath.Join(rootDir, filepath.FromSlash(rel))
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			out = append(out, rel)
		}
	}
	checkAdd("factory.yaml")

	for _, dir := range []string{"secrets", "triggers", "artifacts", "runtimes", "automations", "skills", ".github/workflows"} {
		absSub := filepath.Join(rootDir, filepath.FromSlash(dir))
		_ = filepath.WalkDir(absSub, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(rootDir, path)
			if err != nil {
				return nil
			}
			out = append(out, filepath.ToSlash(rel))
			return nil
		})
	}
	sort.Strings(out)
	return out
}

func scanSOPSEncryptedFile(rel string, raw []byte) []Finding {
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return []Finding{{
			Scope:       ScopeSecrets,
			Check:       "secrets.sops_encrypted",
			Status:      StatusFail,
			File:        rel,
			Message:     "SOPS encrypted bundle failed YAML parsing",
			Remediation: "Re-encrypt secrets/<name>.enc.yaml using `sops -e`.",
		}}
	}
	if _, hasSops := doc["sops"]; !hasSops {
		return []Finding{{
			Scope:       ScopeSecrets,
			Check:       "secrets.sops_encrypted",
			Status:      StatusFail,
			File:        rel,
			Message:     "*.enc.yaml file is missing required top-level `sops:` encryption metadata",
			Remediation: "Encrypt the file with `sops -e -i` before committing.",
		}}
	}
	return scanUnencryptedSOPSLeaf(rel, doc)
}

func scanUnencryptedSOPSLeaf(rel string, doc map[string]any) []Finding {
	var out []Finding
	var walk func(path string, val any)
	walk = func(path string, val any) {
		switch typed := val.(type) {
		case map[string]any:
			for k, v := range typed {
				if k == "sops" && path == "" {
					continue
				}
				next := k
				if path != "" {
					next = path + "." + k
				}
				walk(next, v)
			}
		case []any:
			for i, v := range typed {
				walk(fmt.Sprintf("%s[%d]", path, i), v)
			}
		case string:
			trimmed := strings.TrimSpace(typed)
			if trimmed != "" && !strings.HasPrefix(trimmed, "ENC[") {
				out = append(out, Finding{
					Scope:       ScopeSecrets,
					Check:       "secrets.sops_encrypted",
					Status:      StatusFail,
					File:        rel,
					Message:     fmt.Sprintf("unencrypted SOPS scalar at path %q", path),
					Remediation: "Re-encrypt all values in *.enc.yaml with SOPS (`ENC[...]`).",
				})
			}
		case nil:
		default:
			out = append(out, Finding{
				Scope:       ScopeSecrets,
				Check:       "secrets.sops_encrypted",
				Status:      StatusFail,
				File:        rel,
				Message:     fmt.Sprintf("unencrypted scalar value at path %q", path),
				Remediation: "Encrypt every value in *.enc.yaml with SOPS (`ENC[...]`).",
			})
		}
	}
	walk("", doc)
	return out
}

func scanYAMLKeys(rel string, raw []byte) []Finding {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	var out []Finding
	var walk func(node *yaml.Node, path string)
	walk = func(node *yaml.Node, path string) {
		if node == nil {
			return
		}
		switch node.Kind {
		case yaml.DocumentNode:
			for _, c := range node.Content {
				walk(c, path)
			}
		case yaml.MappingNode:
			for i := 0; i+1 < len(node.Content); i += 2 {
				kNode := node.Content[i]
				vNode := node.Content[i+1]
				keyName := strings.TrimSpace(kNode.Value)
				nextPath := keyName
				if path != "" {
					nextPath = path + "." + keyName
				}
				if vNode.Kind == yaml.ScalarNode && isSuspiciousKeyValue(keyName, vNode.Value) {
					out = append(out, Finding{
						Scope:       ScopeSecrets,
						Check:       "secrets.literal_credential",
						Status:      StatusFail,
						File:        rel,
						Line:        vNode.Line,
						Message:     fmt.Sprintf("literal value assigned to sensitive field %q", nextPath),
						Remediation: "Replace literal secret values with a `<provider>://<path>` URI or GitHub Actions `${{ secrets.* }}` reference.",
					})
				}
				walk(vNode, nextPath)
			}
		case yaml.SequenceNode:
			for idx, c := range node.Content {
				walk(c, fmt.Sprintf("%s[%d]", path, idx))
			}
		}
	}
	walk(&doc, "")
	return out
}

func isSuspiciousKeyValue(key, value string) bool {
	return secrets.IsSuspiciousKeyValue(key, value)
}

// ContainsSecretSignature reports whether text matches any high-confidence credential or private-key pattern.
func ContainsSecretSignature(text string) bool {
	return secrets.ContainsSecretSignature(text)
}

// IsSuspiciousKeyValue reports whether a key/value pair looks like a hardcoded credential literal.
func IsSuspiciousKeyValue(key, value string) bool {
	return secrets.IsSuspiciousKeyValue(key, value)
}
