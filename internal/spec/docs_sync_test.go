package spec

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	osf "github.com/ifokeev/open-software-factory"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func repoRootDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to locate current test file path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func TestDocsSchemaTablesInSync(t *testing.T) {
	root := repoRootDir(t)
	stale, err := SyncRepoSchemaDocs(root, false)
	if err != nil {
		t.Fatalf("SyncRepoSchemaDocs failed: %v", err)
	}
	if len(stale) > 0 {
		t.Fatalf("schema documentation tables out of sync (%v); run 'make gen-docs' to update", stale)
	}
}

func TestDocsSchemaCoverage(t *testing.T) {
	root := repoRootDir(t)
	specRefBytes, err := os.ReadFile(filepath.Join(root, "docs", "spec-reference.md"))
	if err != nil {
		t.Fatalf("read docs/spec-reference.md: %v", err)
	}
	specRef := string(specRefBytes)

	skillBytes, err := os.ReadFile(filepath.Join(root, "template", ".agents", "skills", "configure-factory", "SKILL.md"))
	if err != nil {
		t.Fatalf("read configure-factory SKILL.md: %v", err)
	}
	skillDoc := string(skillBytes)

	userAuthored := map[string]bool{
		"factory.schema.json":         true,
		"secret-provider.schema.json": true,
		"trigger.schema.json":         true,
		"artifact-store.schema.json":  true,
		"runtime.schema.json":         true,
		"automation.schema.json":      true,
	}

	entries, err := fs.ReadDir(osf.SchemasFS, "schemas")
	if err != nil {
		t.Fatalf("read embedded schemas dir: %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".schema.json") {
			continue
		}
		raw, err := osf.SchemasFS.ReadFile("schemas/" + entry.Name())
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		var schemaDoc map[string]any
		if err := json.Unmarshal(raw, &schemaDoc); err != nil {
			t.Fatalf("parse %s: %v", entry.Name(), err)
		}
		props, _ := schemaDoc["properties"].(map[string]any)
		for propKey, rawProp := range props {
			if !strings.Contains(specRef, propKey) {
				t.Errorf("docs/spec-reference.md missing %s top-level property %q", entry.Name(), propKey)
			}
			if userAuthored[entry.Name()] && !strings.Contains(skillDoc, propKey) {
				t.Errorf("configure-factory SKILL.md missing %s top-level property %q", entry.Name(), propKey)
			}
			if propMap, ok := rawProp.(map[string]any); ok {
				if enums, ok := propMap["enum"].([]any); ok {
					for _, e := range enums {
						if es, ok := e.(string); ok && !strings.Contains(specRef, es) {
							t.Errorf("docs/spec-reference.md missing %s.%s enum value %q", entry.Name(), propKey, es)
						}
					}
				}
			}
		}
	}
}

func TestDocsYAMLExamplesMatchSchemas(t *testing.T) {
	root := repoRootDir(t)
	schemas, err := compileSchemas()
	if err != nil {
		t.Fatalf("compileSchemas: %v", err)
	}

	schemaByTag := map[string]*jsonschema.Schema{
		"factory":         schemas.factory,
		"secret-provider": schemas.secretProvider,
		"trigger":         schemas.trigger,
		"artifact-store":  schemas.artifactStore,
		"runtime":         schemas.runtime,
		"automation":      schemas.automation,
	}

	tagRe := regexp.MustCompile(`(?s)<!--\s*osf-schema:\s*([a-z0-9-]+)\s*-->\s*\r?\n\s*` + "```" + `[a-zA-Z0-9_-]*\r?\n(.*?)\r?\n\s*` + "```")

	var targets []string
	targets = append(targets,
		filepath.Join(root, "README.md"),
		filepath.Join(root, "template", ".agents", "skills", "configure-factory", "SKILL.md"),
	)
	docMatches, err := filepath.Glob(filepath.Join(root, "docs", "*.md"))
	if err != nil {
		t.Fatalf("glob docs/*.md: %v", err)
	}
	targets = append(targets, docMatches...)

	validatedCount := 0
	for _, p := range targets {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		matches := tagRe.FindAllStringSubmatch(string(raw), -1)
		for idx, m := range matches {
			tagName := m[1]
			block := dedentBlock(m[2])
			schema, ok := schemaByTag[tagName]
			if !ok {
				t.Fatalf("%s example #%d uses unknown osf-schema tag %q", p, idx+1, tagName)
			}

			yamlPayload := block
			if tagName == "automation" {
				fm, _, parseErr := ParseFrontmatter(block)
				if parseErr != nil {
					t.Fatalf("%s automation example #%d invalid frontmatter: %v", p, idx+1, parseErr)
				}
				yamlPayload = fm
			}
			if err := validateYAMLAgainstSchema([]byte(yamlPayload), schema); err != nil {
				t.Fatalf("%s example #%d failed %s schema validation: %v\n--- snippet ---\n%s", p, idx+1, tagName, err, yamlPayload)
			}
			validatedCount++
		}
	}

	if validatedCount < 8 {
		t.Fatalf("expected at least 8 schema-tagged doc YAML examples, validated only %d", validatedCount)
	}
}

func TestTemplateManifestInSync(t *testing.T) {
	root := repoRootDir(t)
	tree, err := ValidateDir(filepath.Join(root, "template"))
	if err != nil {
		t.Fatalf("ValidateDir(template): %v", err)
	}
	manifest, err := CompileManifest(tree)
	if err != nil {
		t.Fatalf("CompileManifest(template): %v", err)
	}
	expected, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatalf("marshal compiled template manifest: %v", err)
	}
	expected = append(expected, '\n')

	manifestPath := filepath.Join(root, "cloudflare-ingress", "src", "manifest.json")
	actual, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read %s: %v", manifestPath, err)
	}
	if !bytes.Equal(actual, expected) {
		t.Fatalf("cloudflare-ingress/src/manifest.json is out of sync with template/; run 'make gen-docs' to update")
	}
}

func TestDocsLinksImagesAndHygiene(t *testing.T) {
	root := repoRootDir(t)
	linkRe := regexp.MustCompile(`(?:!?\[[^\]]*\]\(([^)#\s]+)|<img[^>]+src="([^"]+)")`)
	prdRe := regexp.MustCompile(`\bPRD\b`)
	wranglerRe := regexp.MustCompile(`(?i)\bwrangler\b`)

	checkedLinks := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == ".terraform" || name == "bin" || name == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		text := string(raw)
		rel, _ := filepath.Rel(root, p)
		if prdRe.MatchString(text) {
			t.Errorf("%s contains forbidden PRD mention", rel)
		}
		if wranglerRe.MatchString(text) {
			t.Errorf("%s contains forbidden wrangler mention", rel)
		}
		for _, m := range linkRe.FindAllStringSubmatch(text, -1) {
			target := m[1]
			if target == "" {
				target = m[2]
			}
			if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			checkedLinks++
			resolved := filepath.Clean(filepath.Join(filepath.Dir(p), target))
			if _, statErr := os.Stat(resolved); statErr != nil {
				t.Errorf("%s references missing local path %q", rel, target)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk markdown files: %v", err)
	}
	if checkedLinks == 0 {
		t.Fatal("expected local links/images to be checked")
	}
}

func dedentBlock(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	minIndent := -1
	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if trimmed == "" {
			continue
		}
		indent := len(line) - len(trimmed)
		if minIndent < 0 || indent < minIndent {
			minIndent = indent
		}
	}
	if minIndent > 0 {
		for i, line := range lines {
			if len(line) >= minIndent {
				lines[i] = line[minIndent:]
			} else {
				lines[i] = strings.TrimLeft(line, " \t")
			}
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
