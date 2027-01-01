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
	"time"

	osf "github.com/ifokeev/open-software-factory"
	"github.com/robfig/cron/v3"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

var (
	utcCronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

	providerIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)
	triggerIDPattern  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)

	validGitHubEvents = []string{
		"issue_labeled",
		"issue_comment_created",
		"pr_review_submitted",
		"push",
	}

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
	factory        *jsonschema.Schema
	secretProvider *jsonschema.Schema
	trigger        *jsonschema.Schema
	artifactStore  *jsonschema.Schema
	runtime        *jsonschema.Schema
	automation     *jsonschema.Schema
	runnerPolicy   *jsonschema.Schema
	manifest       *jsonschema.Schema
}

func compileSchemas() (*schemaSet, error) {
	c := jsonschema.NewCompiler()
	files := map[string]string{
		"https://open-software-factory.dev/schemas/osfs-0.1/factory.schema.json":         "schemas/factory.schema.json",
		"https://open-software-factory.dev/schemas/osfs-0.1/secret-provider.schema.json": "schemas/secret-provider.schema.json",
		"https://open-software-factory.dev/schemas/osfs-0.1/trigger.schema.json":         "schemas/trigger.schema.json",
		"https://open-software-factory.dev/schemas/osfs-0.1/artifact-store.schema.json":  "schemas/artifact-store.schema.json",
		"https://open-software-factory.dev/schemas/osfs-0.1/runtime.schema.json":         "schemas/runtime.schema.json",
		"https://open-software-factory.dev/schemas/osfs-0.1/automation.schema.json":      "schemas/automation.schema.json",
		"https://open-software-factory.dev/schemas/osfs-0.1/runner-policy.schema.json":   "schemas/runner-policy.schema.json",
		"https://open-software-factory.dev/schemas/osfs-0.1/manifest.schema.json":        "schemas/manifest.schema.json",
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
	if set.secretProvider, err = load("https://open-software-factory.dev/schemas/osfs-0.1/secret-provider.schema.json"); err != nil {
		return nil, err
	}
	if set.trigger, err = load("https://open-software-factory.dev/schemas/osfs-0.1/trigger.schema.json"); err != nil {
		return nil, err
	}
	if set.artifactStore, err = load("https://open-software-factory.dev/schemas/osfs-0.1/artifact-store.schema.json"); err != nil {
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

	if err := validateSecretsDir(absRoot, schemas.secretProvider); err != nil {
		return nil, err
	}
	if err := validateTriggerSchemas(absRoot, schemas.trigger); err != nil {
		return nil, err
	}
	if err := validateArtifactStoreSchemas(absRoot, schemas.artifactStore); err != nil {
		return nil, err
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

func validateSecretsDir(root string, schema *jsonschema.Schema) error {
	dir := filepath.Join(root, "secrets")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("secrets/ directory is required and must contain at least one secret provider spec")
		}
		return err
	}

	providerCount := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			return fmt.Errorf("unexpected subdirectory secrets/%s (only <provider>.yaml and *.enc.yaml files are allowed)", name)
		}
		fullPath := filepath.Join(dir, name)
		if strings.HasSuffix(name, ".enc.yaml") {
			raw, err := os.ReadFile(fullPath)
			if err != nil {
				return err
			}
			if err := validateSOPSEncryptedYAML("secrets/"+name, raw); err != nil {
				return err
			}
			continue
		}
		if name == "README.md" || name == ".gitkeep" {
			continue
		}
		if filepath.Ext(name) != ".yaml" {
			return fmt.Errorf("secrets/%s is not allowed (expected <provider>.yaml or <name>.enc.yaml; never commit plaintext credentials)", name)
		}

		id := strings.TrimSuffix(name, ".yaml")
		if !providerIDPattern.MatchString(id) {
			return fmt.Errorf("secrets/%s filename stem %q must match ^[a-zA-Z0-9][a-zA-Z0-9_-]*$", name, id)
		}
		providerCount++
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			return err
		}
		if err := checkNoPlaintextSecrets("secrets/"+name, string(raw)); err != nil {
			return err
		}
		if err := validateYAMLAgainstSchema(raw, schema); err != nil {
			return fmt.Errorf("secrets/%s schema validation failed: %w", name, err)
		}
	}
	if providerCount == 0 {
		return fmt.Errorf("secrets/ must contain at least one <provider>.yaml file")
	}
	return nil
}

func validateSOPSEncryptedYAML(contextName string, raw []byte) error {
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("%s YAML parse error: %w", contextName, err)
	}
	if len(doc) == 0 {
		return fmt.Errorf("%s is empty (expected SOPS-encrypted YAML with sops metadata)", contextName)
	}
	sopsRaw, ok := doc["sops"]
	if !ok {
		return fmt.Errorf("%s must contain top-level 'sops:' encryption metadata (plaintext *.enc.yaml files are rejected)", contextName)
	}
	sopsMap, ok := sopsRaw.(map[string]any)
	if !ok || len(sopsMap) == 0 {
		return fmt.Errorf("%s has invalid 'sops:' metadata block", contextName)
	}
	for k, v := range doc {
		if k == "sops" {
			continue
		}
		if err := ensureAllLeafValuesEncrypted(contextName+"."+k, v); err != nil {
			return err
		}
	}
	return nil
}

func ensureAllLeafValuesEncrypted(path string, val any) error {
	switch typed := val.(type) {
	case map[string]any:
		for k, child := range typed {
			if err := ensureAllLeafValuesEncrypted(path+"."+k, child); err != nil {
				return err
			}
		}
		return nil
	case []any:
		for i, child := range typed {
			if err := ensureAllLeafValuesEncrypted(fmt.Sprintf("%s[%d]", path, i), child); err != nil {
				return err
			}
		}
		return nil
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return nil
		}
		if !strings.HasPrefix(trimmed, "ENC[") {
			return fmt.Errorf("%s contains unencrypted string value; encrypt *.enc.yaml files with SOPS before committing", path)
		}
		return nil
	case nil:
		return nil
	default:
		return fmt.Errorf("%s contains unencrypted scalar value (%T); encrypt *.enc.yaml files with SOPS before committing", path, typed)
	}
}

func validateTriggerSchemas(root string, schema *jsonschema.Schema) error {
	dir := filepath.Join(root, "triggers")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			return fmt.Errorf("unexpected subdirectory triggers/%s", name)
		}
		if name == "README.md" || name == ".gitkeep" {
			continue
		}
		if filepath.Ext(name) != ".yaml" {
			return fmt.Errorf("triggers/%s is not allowed (expected <trigger-name>.yaml)", name)
		}
		id := strings.TrimSuffix(name, ".yaml")
		if id == "manual" {
			return fmt.Errorf("triggers/manual.yaml uses reserved name 'manual' (built-in manual workflow_dispatch needs no file)")
		}
		if !triggerIDPattern.MatchString(id) {
			return fmt.Errorf("triggers/%s filename stem %q must match ^[a-zA-Z0-9][a-zA-Z0-9_-]*$", name, id)
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if err := checkNoPlaintextSecrets("triggers/"+name, string(raw)); err != nil {
			return err
		}
		if err := validateYAMLAgainstSchema(raw, schema); err != nil {
			return fmt.Errorf("triggers/%s schema validation failed: %w", name, err)
		}
	}
	return nil
}

func validateArtifactStoreSchemas(root string, schema *jsonschema.Schema) error {
	dir := filepath.Join(root, "artifacts")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			return fmt.Errorf("unexpected subdirectory artifacts/%s (only <store-id>.yaml files are allowed)", name)
		}
		if name == "README.md" || name == ".gitkeep" {
			continue
		}
		if filepath.Ext(name) != ".yaml" {
			return fmt.Errorf("artifacts/%s is not allowed (expected <store-id>.yaml; never commit binaries or plaintext credentials)", name)
		}
		id := strings.TrimSuffix(name, ".yaml")
		if !triggerIDPattern.MatchString(id) || strings.Contains(id, "__") {
			return fmt.Errorf("artifacts/%s filename stem %q must match ^[a-zA-Z0-9][a-zA-Z0-9_-]*$ and cannot contain '__'", name, id)
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if err := checkNoPlaintextSecrets("artifacts/"+name, string(raw)); err != nil {
			return err
		}
		if err := validateYAMLAgainstSchema(raw, schema); err != nil {
			return fmt.Errorf("artifacts/%s schema validation failed: %w", name, err)
		}
	}
	return nil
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
	if len(tree.Factory.SecretProviders) == 0 {
		return fmt.Errorf("at least one secret provider must be defined under secrets/")
	}
	if len(tree.Runtimes) == 0 {
		return fmt.Errorf("at least one runtime must be defined under runtimes/")
	}

	// Validate triggers/*.yaml (reject reserved 'manual' name and validate cron expressions).
	for _, trigID := range SortedKeys(tree.Triggers) {
		if trigID == "manual" {
			return fmt.Errorf("triggers/manual.yaml uses reserved name 'manual'")
		}
		td := tree.Triggers[trigID]
		if td.Type == "cron" {
			if _, err := utcCronParser.Parse(td.Cron); err != nil {
				return fmt.Errorf("triggers/%s.yaml invalid 5-field UTC cron %q: %w", trigID, td.Cron, err)
			}
		}
	}

	// Validate sops file paths don't traverse outside RootDir.
	for _, spID := range SortedKeys(tree.Factory.SecretProviders) {
		sp := tree.Factory.SecretProviders[spID]
		if sp.Type == "sops" && !filepath.IsAbs(sp.File) && tree.RootDir != "" {
			clean := filepath.Clean(filepath.Join(tree.RootDir, sp.File))
			rel, err := filepath.Rel(tree.RootDir, clean)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return fmt.Errorf("secret provider %q sops file %q escapes factory root", spID, sp.File)
			}
		}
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
			return fmt.Errorf("github.appPrivateKeyRef references undeclared secret provider %q (check secrets/%s.yaml)", providerID, providerID)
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
				return fmt.Errorf("project %q secret %q references undeclared secret provider %q (check secrets/%s.yaml)", projID, envKey, providerID, providerID)
			}
		}
	}

	// Validate runtimes -> projects allowlist & harness adapters.
	for _, storeID := range SortedKeys(tree.ArtifactStores) {
		if err := validateArtifactStoreInvariants(tree, storeID, tree.ArtifactStores[storeID]); err != nil {
			return err
		}
	}

	// Validate runtimes -> projects allowlist & harness adapters.
	for _, rtName := range SortedKeys(tree.Runtimes) {
		rt := tree.Runtimes[rtName]
		for _, projID := range rt.Projects {
			if _, ok := tree.Factory.Projects[projID]; !ok {
				return fmt.Errorf("runtime %q references unknown project %q", rtName, projID)
			}
		}
		for _, hName := range SortedKeys(rt.Harnesses) {
			hCfg := rt.Harnesses[hName]
			canonical, ok := CanonicalHarnessAdapter(hCfg.EffectiveAdapter(hName))
			if !ok {
				return fmt.Errorf("runtime %q harness %q has unsupported adapter %q (supported: %s; or set adapter: custom)",
					rtName, hName, hCfg.EffectiveAdapter(hName), strings.Join(SupportedHarnessAdapters(), ", "))
			}
			if hCfg.PromptMode != "" && canonical != "custom" {
				return fmt.Errorf("runtime %q harness %q cannot set promptMode unless adapter resolves to 'custom'", rtName, hName)
			}
		}
	}

	// Ensure hydrated trigger metadata is populated before checking automations.
	hydrateAutomationTriggers(tree)

	// Validate automations -> project, runtime, harness, prompt, and named trigger references.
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
		for i, chk := range auto.Checks {
			if strings.TrimSpace(chk.Command) == "" {
				return fmt.Errorf("automation %q checks[%d] command must be non-empty", autoID, i)
			}
			if chk.Timeout != "" {
				d, err := time.ParseDuration(chk.Timeout)
				if err != nil || d <= 0 {
					return fmt.Errorf("automation %q checks[%d] timeout %q must be a positive duration", autoID, i, chk.Timeout)
				}
			}
		}
		if auto.Review != nil {
			revHarness := strings.TrimSpace(auto.Review.Harness)
			if revHarness == "" {
				return fmt.Errorf("automation %q review.harness must be non-empty", autoID)
			}
			if _, ok := rt.Harnesses[revHarness]; !ok {
				return fmt.Errorf("automation %q review uses harness %q, which is not configured on runtime %q", autoID, revHarness, rtName)
			}
			if auto.Review.Timeout != "" {
				d, err := time.ParseDuration(auto.Review.Timeout)
				if err != nil || d <= 0 {
					return fmt.Errorf("automation %q review.timeout %q must be a positive duration", autoID, auto.Review.Timeout)
				}
			}
		}
		if auto.Retry != nil {
			if auto.Retry.MaxAttempts < 0 || auto.Retry.MaxAttempts > 50 {
				return fmt.Errorf("automation %q retry.maxAttempts must be between 1 and 50", autoID)
			}
			if auto.Retry.CircuitBreakerThreshold < 0 || auto.Retry.CircuitBreakerThreshold > 20 {
				return fmt.Errorf("automation %q retry.circuitBreakerThreshold must be between 1 and 20", autoID)
			}
			if auto.Retry.Cooldown != "" {
				d, err := time.ParseDuration(auto.Retry.Cooldown)
				if err != nil || d <= 0 {
					return fmt.Errorf("automation %q retry.cooldown %q must be a positive duration", autoID, auto.Retry.Cooldown)
				}
			}
		}
		if auto.State != nil {
			branch := auto.State.EffectiveBranch()
			lowerBranch := strings.ToLower(branch)
			if branch == "main" || branch == "master" || branch == "HEAD" ||
				strings.Contains(branch, "..") || strings.HasPrefix(branch, "/") ||
				strings.HasPrefix(branch, "-") || strings.HasPrefix(lowerBranch, ".github/") {
				return fmt.Errorf("automation %q state.branch %q is forbidden (must use an isolated state branch outside main/master)", autoID, branch)
			}
			if auto.State.MaxBytes != 0 && (auto.State.MaxBytes < 1024 || auto.State.MaxBytes > 262144) {
				return fmt.Errorf("automation %q state.maxBytes must be between 1024 and 262144", autoID)
			}
			maxArtifactCap := 5242880
			if storeID := strings.TrimSpace(auto.State.Artifacts); storeID != "" {
				st, ok := tree.ArtifactStores[storeID]
				if !ok {
					return fmt.Errorf("automation %q state.artifacts references unknown store %q (expected artifacts/%s.yaml)", autoID, storeID, storeID)
				}
				maxArtifactCap = 104857600
				if auto.State.EffectiveAttachMode() == "presigned-read" && st.Type != "r2" && st.Type != "s3" && st.Type != "gcs" {
					return fmt.Errorf("automation %q state.attachMode=presigned-read is only supported for r2, s3, or gcs stores (got %q)", autoID, st.Type)
				}
			} else if auto.State.EffectiveAttachMode() == "presigned-read" {
				return fmt.Errorf("automation %q state.attachMode=presigned-read requires state.artifacts referencing an r2, s3, or gcs store", autoID)
			}
			if auto.State.ArtifactMaxBytes != 0 && (auto.State.ArtifactMaxBytes < 1024 || auto.State.ArtifactMaxBytes > maxArtifactCap) {
				return fmt.Errorf("automation %q state.artifactMaxBytes must be between 1024 and %d", autoID, maxArtifactCap)
			}
		}
		for i, trig := range auto.Triggers {
			if trig.Name == "manual" {
				if trig.Event != "" || trig.Label != "" {
					return fmt.Errorf("automation %q trigger[%d] 'manual' cannot specify 'event' or 'label'", autoID, i)
				}
				continue
			}
			td, ok := tree.Triggers[trig.Name]
			if !ok {
				return fmt.Errorf("automation %q trigger[%d] references unknown trigger %q (expected triggers/%s.yaml)", autoID, i, trig.Name, trig.Name)
			}
			switch td.Type {
			case "cron":
				if trig.Event != "" || trig.Label != "" {
					return fmt.Errorf("automation %q trigger[%d] references cron trigger %q and cannot specify 'event' or 'label'", autoID, i, trig.Name)
				}
			case "webhook":
				switch td.Provider {
				case "github":
					if trig.Event == "" || !slices.Contains(validGitHubEvents, trig.Event) {
						return fmt.Errorf("automation %q trigger[%d] uses github trigger %q so event must be one of %v", autoID, i, trig.Name, validGitHubEvents)
					}
				case "generic":
					if trig.Label != "" {
						return fmt.Errorf("automation %q trigger[%d] cannot specify 'label' with generic trigger %q", autoID, i, trig.Name)
					}
					if auto.ApprovalEnvironment == "" && !auto.TrustCloudflareHMAC {
						return fmt.Errorf("automation %q uses generic webhook trigger %q and must set 'approvalEnvironment' (or explicitly opt out with 'trustCloudflareHmac: true')", autoID, trig.Name)
					}
				default:
					return fmt.Errorf("automation %q trigger[%d] references webhook trigger %q with unsupported provider %q", autoID, i, trig.Name, td.Provider)
				}
			default:
				return fmt.Errorf("automation %q trigger[%d] references trigger %q with unsupported type %q", autoID, i, trig.Name, td.Type)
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

func validateArtifactStoreInvariants(tree *FactoryTree, storeID string, st ArtifactStore) error {
	ctxName := "artifacts/" + storeID + ".yaml"
	if strings.Contains(storeID, "__") {
		return fmt.Errorf("%s store ID cannot contain '__'", ctxName)
	}
	prefix := st.EffectivePrefix()
	if strings.Contains(prefix, "..") || strings.HasPrefix(prefix, "/") || strings.HasPrefix(prefix, "-") || strings.ContainsRune(prefix, '\x00') {
		return fmt.Errorf("%s prefix %q must stay relative without '..' segments", ctxName, prefix)
	}
	if st.Type == "cloudflare-artifacts" && strings.Contains(prefix, "__") {
		return fmt.Errorf("%s prefix %q cannot contain '__' for cloudflare-artifacts", ctxName, prefix)
	}

	if st.Type == "local" {
		cleanPath := filepath.Clean(strings.TrimSpace(st.Path))
		lower := strings.ToLower(cleanPath)
		if strings.Contains(st.Path, "..") || strings.HasPrefix(lower, "/etc/osf") || strings.Contains(lower, "/.git") || strings.HasPrefix(lower, ".git") {
			return fmt.Errorf("%s local path %q targets a forbidden location", ctxName, st.Path)
		}
		return nil
	}

	checkRef := func(field, uri string) error {
		if strings.TrimSpace(uri) == "" {
			return nil
		}
		if err := checkNoPlaintextSecrets(ctxName+" "+field, uri); err != nil {
			return err
		}
		providerID, _, err := ParseSecretURI(uri)
		if err != nil {
			return fmt.Errorf("%s %s: %w", ctxName, field, err)
		}
		if _, ok := tree.Factory.SecretProviders[providerID]; !ok {
			return fmt.Errorf("%s %s references undeclared secret provider %q (check secrets/%s.yaml)", ctxName, field, providerID, providerID)
		}
		return nil
	}

	if st.Auth != nil {
		if st.Auth.TTL != "" {
			d, err := time.ParseDuration(st.Auth.TTL)
			if err != nil || d < time.Minute || d > 24*time.Hour {
				return fmt.Errorf("%s auth.ttl %q must be between 1m and 24h", ctxName, st.Auth.TTL)
			}
		}
		for field, uri := range map[string]string{
			"auth.apiTokenRef":          st.Auth.APITokenRef,
			"auth.parentAccessKeyIdRef": st.Auth.ParentAccessKeyIDRef,
			"auth.accessKeyIdRef":       st.Auth.AccessKeyIDRef,
			"auth.secretAccessKeyRef":   st.Auth.SecretAccessKeyRef,
			"auth.serviceAccountKeyRef": st.Auth.ServiceAccountKeyRef,
			"auth.tokenRef":             st.Auth.TokenRef,
			"auth.appPrivateKeyRef":     st.Auth.AppPrivateKeyRef,
		} {
			if err := checkRef(field, uri); err != nil {
				return err
			}
		}
	}

	authType := ""
	if st.Auth != nil {
		authType = st.Auth.Type
	}
	switch st.Type {
	case "r2":
		switch authType {
		case "temp-credentials":
			if st.Auth.APITokenRef == "" || st.Auth.ParentAccessKeyIDRef == "" {
				return fmt.Errorf("%s r2 temp-credentials requires auth.apiTokenRef and auth.parentAccessKeyIdRef", ctxName)
			}
		case "static":
			if st.Auth.AccessKeyIDRef == "" || st.Auth.SecretAccessKeyRef == "" {
				return fmt.Errorf("%s r2 static auth requires auth.accessKeyIdRef and auth.secretAccessKeyRef", ctxName)
			}
		default:
			return fmt.Errorf("%s r2 auth.type %q must be temp-credentials or static", ctxName, authType)
		}
	case "s3":
		switch authType {
		case "sts-assume-role":
			if st.Auth.RoleARN == "" {
				return fmt.Errorf("%s s3 sts-assume-role requires auth.roleArn", ctxName)
			}
		case "static":
			if st.Auth.AccessKeyIDRef == "" || st.Auth.SecretAccessKeyRef == "" {
				return fmt.Errorf("%s s3 static auth requires auth.accessKeyIdRef and auth.secretAccessKeyRef", ctxName)
			}
		default:
			return fmt.Errorf("%s s3 auth.type %q must be sts-assume-role or static", ctxName, authType)
		}
	case "gcs":
		switch authType {
		case "downscoped-token":
			if st.Auth.ServiceAccountKeyRef == "" && st.Auth.TargetServiceAccount == "" {
				return fmt.Errorf("%s gcs downscoped-token requires auth.serviceAccountKeyRef or auth.targetServiceAccount", ctxName)
			}
		case "access-token":
			if st.Auth.TokenRef == "" && st.Auth.ServiceAccountKeyRef == "" {
				return fmt.Errorf("%s gcs access-token requires auth.tokenRef or auth.serviceAccountKeyRef", ctxName)
			}
		default:
			return fmt.Errorf("%s gcs auth.type %q must be downscoped-token or access-token", ctxName, authType)
		}
	case "git-repo":
		if authType == "" || authType == "github-app" {
			appID := tree.Factory.GitHub.AppID
			keyRef := tree.Factory.GitHub.AppPrivateKeyRef
			if st.Auth != nil && st.Auth.AppID != "" {
				appID = st.Auth.AppID
			}
			if st.Auth != nil && st.Auth.AppPrivateKeyRef != "" {
				keyRef = st.Auth.AppPrivateKeyRef
			}
			_ = appID
			_ = keyRef
		} else if authType == "token" {
			if st.Auth == nil || st.Auth.TokenRef == "" {
				return fmt.Errorf("%s git-repo token auth requires auth.tokenRef", ctxName)
			}
		} else {
			return fmt.Errorf("%s git-repo auth.type %q must be github-app or token", ctxName, authType)
		}
	case "cloudflare-artifacts":
		if authType != "api-token" || st.Auth == nil || st.Auth.APITokenRef == "" {
			return fmt.Errorf("%s cloudflare-artifacts requires auth.type=api-token and auth.apiTokenRef", ctxName)
		}
	}
	return nil
}
