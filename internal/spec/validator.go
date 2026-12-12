package spec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	osf "github.com/open-software-factory/open-software-factory"
	"github.com/robfig/cron/v3"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

var (
	utcCronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

	// Reject obvious embedded secrets or private key blocks inside factory YAML.
	plaintextSecretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`ops_eyJ[A-Za-z0-9_-]{10,}`),
		regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`),
		regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`),
		regexp.MustCompile(`sk-[A-Za-z0-9_-]{20,}`),
		regexp.MustCompile(`-----BEGIN [A-Z0-9 ]+PRIVATE KEY-----`),
	}
)

type schemaSet struct {
	factory      *jsonschema.Schema
	runtime      *jsonschema.Schema
	automation   *jsonschema.Schema
	runnerPolicy *jsonschema.Schema
	manifest     *jsonschema.Schema
}

func compileSchemas() (*schemaSet, error) {
	c := jsonschema.NewCompiler()
	files := map[string]string{
		"https://open-software-factory.dev/schemas/osfs-0.1/factory.schema.json":       "schemas/factory.schema.json",
		"https://open-software-factory.dev/schemas/osfs-0.1/runtime.schema.json":       "schemas/runtime.schema.json",
		"https://open-software-factory.dev/schemas/osfs-0.1/automation.schema.json":    "schemas/automation.schema.json",
		"https://open-software-factory.dev/schemas/osfs-0.1/runner-policy.schema.json": "schemas/runner-policy.schema.json",
		"https://open-software-factory.dev/schemas/osfs-0.1/manifest.schema.json":      "schemas/manifest.schema.json",
	}
	for id, path := range files {
		raw, err := osf.SchemasFS.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read embedded schema %s: %w", path, err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("parse schema %s: %w", path, err)
		}
		if err := c.AddResource(id, doc); err != nil {
			return nil, fmt.Errorf("register schema %s: %w", path, err)
		}
	}

	load := func(id string) (*jsonschema.Schema, error) {
		s, err := c.Compile(id)
		if err != nil {
			return nil, fmt.Errorf("compile schema %s: %w", id, err)
		}
		return s, nil
	}

	var set schemaSet
	var err error
	if set.factory, err = load("https://open-software-factory.dev/schemas/osfs-0.1/factory.schema.json"); err != nil {
		return nil, err
	}
	if set.runtime, err = load("https://open-software-factory.dev/schemas/osfs-0.1/runtime.schema.json"); err != nil {
		return nil, err
	}
	if set.automation, err = load("https://open-software-factory.dev/schemas/osfs-0.1/automation.schema.json"); err != nil {
		return nil, err
	}
	if set.runnerPolicy, err = load("https://open-software-factory.dev/schemas/osfs-0.1/runner-policy.schema.json"); err != nil {
		return nil, err
	}
	if set.manifest, err = load("https://open-software-factory.dev/schemas/osfs-0.1/manifest.schema.json"); err != nil {
		return nil, err
	}
	return &set, nil
}

func validateYAMLAgainstSchema(yamlBytes []byte, schema *jsonschema.Schema) error {
	var raw any
	if err := yaml.Unmarshal(yamlBytes, &raw); err != nil {
		return fmt.Errorf("YAML parse error: %w", err)
	}
	if raw == nil {
		raw = map[string]any{}
	}
	// Round-trip through JSON so integer/float/object types match JSON Schema expectations cleanly.
	jsonBytes, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("convert YAML to JSON: %w", err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(jsonBytes))
	if err != nil {
		return fmt.Errorf("decode JSON representation: %w", err)
	}
	return schema.Validate(doc)
}

// ValidateDir loads and validates an entire Open Software Factory directory tree.
func ValidateDir(rootDir string) (*FactoryTree, error) {
	schemas, err := compileSchemas()
	if err != nil {
		return nil, err
	}

	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, err
	}

	// 1. Validate raw YAML documents against JSON Schema 2020-12.
	factoryBytes, err := os.ReadFile(filepath.Join(absRoot, "factory.yaml"))
	if err != nil {
		return nil, fmt.Errorf("read factory.yaml: %w", err)
	}
	if err := checkNoPlaintextSecrets("factory.yaml", string(factoryBytes)); err != nil {
		return nil, err
	}
	if err := validateYAMLAgainstSchema(factoryBytes, schemas.factory); err != nil {
		return nil, fmt.Errorf("factory.yaml schema validation failed: %w", err)
	}

	if err := validateRuntimeSchemas(absRoot, schemas.runtime); err != nil {
		return nil, err
	}
	if err := validateAutomationSchemas(absRoot, schemas.automation); err != nil {
		return nil, err
	}

	// 2. Load typed tree and validate cross-file invariants.
	tree, err := LoadFactoryTree(absRoot)
	if err != nil {
		return nil, err
	}
	if err := ValidateTreeInvariants(tree); err != nil {
		return nil, err
	}
	return tree, nil
}

func validateRuntimeSchemas(root string, schema *jsonschema.Schema) error {
	dir := filepath.Join(root, "runtimes")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("runtimes/ directory is required and must contain at least one runtime")
		}
		return err
	}
	count := 0
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".yaml" {
			continue
		}
		count++
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return err
		}
		if err := checkNoPlaintextSecrets("runtimes/"+entry.Name(), string(raw)); err != nil {
			return err
		}
		if err := validateYAMLAgainstSchema(raw, schema); err != nil {
			return fmt.Errorf("runtimes/%s schema validation failed: %w", entry.Name(), err)
		}
	}
	if count == 0 {
		return fmt.Errorf("runtimes/ must contain at least one .yaml file")
	}
	return nil
}

func validateAutomationSchemas(root string, schema *jsonschema.Schema) error {
	dir := filepath.Join(root, "automations")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".md" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return err
		}
		if err := checkNoPlaintextSecrets("automations/"+entry.Name(), string(raw)); err != nil {
			return err
		}
		fm, _, err := ParseFrontmatter(string(raw))
		if err != nil {
			return fmt.Errorf("automations/%s: %w", entry.Name(), err)
		}
		if err := validateYAMLAgainstSchema([]byte(fm), schema); err != nil {
			return fmt.Errorf("automations/%s frontmatter validation failed: %w", entry.Name(), err)
		}
	}
	return nil
}

// ValidateTreeInvariants enforces all cross-file rules beyond JSON Schema.
func ValidateTreeInvariants(tree *FactoryTree) error {
	if tree.Factory.SchemaVersion != SchemaVersion {
		return fmt.Errorf("factory.yaml schemaVersion must be %q", SchemaVersion)
	}
	if len(tree.Runtimes) == 0 {
		return fmt.Errorf("at least one runtime must be defined under runtimes/")
	}
	if keyRef := tree.Factory.GitHub.AppPrivateKeyRef; keyRef != "" {
		if err := checkNoPlaintextSecrets("github.appPrivateKeyRef", keyRef); err != nil {
			return err
		}
		providerID, _, err := ParseSecretURI(keyRef)
		if err != nil {
			return fmt.Errorf("github.appPrivateKeyRef: %w", err)
		}
		if _, ok := tree.Factory.SecretProviders[providerID]; !ok {
			return fmt.Errorf("github.appPrivateKeyRef references undeclared secretProvider %q", providerID)
		}
	}

	// Validate projects -> defaultRuntime and secret URIs.
	for _, projID := range SortedKeys(tree.Factory.Projects) {
		proj := tree.Factory.Projects[projID]
		if _, ok := tree.Runtimes[proj.DefaultRuntime]; !ok {
			return fmt.Errorf("project %q references unknown defaultRuntime %q", projID, proj.DefaultRuntime)
		}
		for _, envKey := range SortedKeys(proj.Secrets) {
			sec := proj.Secrets[envKey]
			if err := checkNoPlaintextSecrets("project "+projID+" secret "+envKey, sec.Ref); err != nil {
				return err
			}
			providerID, _, err := ParseSecretURI(sec.Ref)
			if err != nil {
				return fmt.Errorf("project %q secret %q: %w", projID, envKey, err)
			}
			if _, ok := tree.Factory.SecretProviders[providerID]; !ok {
				return fmt.Errorf("project %q secret %q references undeclared secretProvider %q", projID, envKey, providerID)
			}
		}
	}

	// Validate runtimes -> projects allowlist.
	for _, rtName := range SortedKeys(tree.Runtimes) {
		rt := tree.Runtimes[rtName]
		for _, projID := range rt.Projects {
			if _, ok := tree.Factory.Projects[projID]; !ok {
				return fmt.Errorf("runtime %q references unknown project %q", rtName, projID)
			}
		}
	}

	// Validate automations -> project, runtime, harness, prompt, cron expressions.
	for _, autoID := range SortedKeys(tree.Automations) {
		auto := tree.Automations[autoID]
		if strings.TrimSpace(auto.Prompt) == "" {
			return fmt.Errorf("automation %q must have a non-empty Markdown prompt body", autoID)
		}
		proj, ok := tree.Factory.Projects[auto.Project]
		if !ok {
			return fmt.Errorf("automation %q references unknown project %q", autoID, auto.Project)
		}
		rtName := auto.Runtime
		if rtName == "" {
			rtName = proj.DefaultRuntime
		}
		rt, ok := tree.Runtimes[rtName]
		if !ok {
			return fmt.Errorf("automation %q references unknown runtime %q", autoID, rtName)
		}
		if !slices.Contains(rt.Projects, auto.Project) {
			return fmt.Errorf("automation %q targets project %q, which is not in runtime %q allowlist", autoID, auto.Project, rtName)
		}
		harnessName := auto.Harness
		if harnessName == "" {
			harnessName = tree.Factory.Defaults.Harness
		}
		if _, ok := rt.Harnesses[harnessName]; !ok {
			return fmt.Errorf("automation %q uses harness %q, which is not configured on runtime %q", autoID, harnessName, rtName)
		}
		for i, trig := range auto.Triggers {
			if trig.Type == "cron" {
				if _, err := utcCronParser.Parse(trig.Cron); err != nil {
					return fmt.Errorf("automation %q trigger[%d] invalid 5-field UTC cron %q: %w", autoID, i, trig.Cron, err)
				}
			}
		}
	}

	// Validate global skills frontmatter & body.
	for _, slug := range SortedKeys(tree.Skills) {
		sk := tree.Skills[slug]
		if sk.Name == "" {
			return fmt.Errorf("skills/%s/SKILL.md missing required frontmatter 'name'", slug)
		}
		if sk.Name != slug {
			return fmt.Errorf("skills/%s/SKILL.md name %q must match directory slug %q", slug, sk.Name, slug)
		}
		if sk.Description == "" {
			return fmt.Errorf("skills/%s/SKILL.md missing required frontmatter 'description'", slug)
		}
		if sk.Body == "" {
			return fmt.Errorf("skills/%s/SKILL.md must have a non-empty body", slug)
		}
	}

	return nil
}

// ValidateManifestJSON validates compiled manifest bytes against manifest.schema.json.
func ValidateManifestJSON(data []byte) error {
	schemas, err := compileSchemas()
	if err != nil {
		return err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decode manifest JSON: %w", err)
	}
	return schemas.manifest.Validate(doc)
}

// ValidateRunnerPolicyYAML validates runner-policy.yaml bytes against runner-policy.schema.json.
func ValidateRunnerPolicyYAML(data []byte) error {
	schemas, err := compileSchemas()
	if err != nil {
		return err
	}
	return validateYAMLAgainstSchema(data, schemas.runnerPolicy)
}

func checkNoPlaintextSecrets(contextName, content string) error {
	for _, pat := range plaintextSecretPatterns {
		if pat.MatchString(content) {
			return fmt.Errorf("%s appears to contain a plaintext secret or private key; store credentials in your secret provider instead", contextName)
		}
	}
	return nil
}
