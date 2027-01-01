package spec

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// SchemaVersion is the supported Open Software Factory specification version.
const SchemaVersion = "osfs/0.1"

// FactoryTree represents a complete loaded factory directory.
type FactoryTree struct {
	RootDir              string
	Factory              Factory
	Triggers             map[string]TriggerDef
	EncryptedSecretFiles []string
	ArtifactStores       map[string]ArtifactStore
	Runtimes             map[string]Runtime
	Automations          map[string]Automation
	Skills               map[string]Skill
}

// ArtifactStore defines one external cross-run artifact and state backend loaded from artifacts/<id>.yaml.
type ArtifactStore struct {
	ID             string        `yaml:"-" json:"-"`
	BaseDir        string        `yaml:"-" json:"-"`
	Description    string        `yaml:"description,omitempty" json:"description,omitempty"`
	Type           string        `yaml:"type" json:"type"`
	AccountID      string        `yaml:"accountId,omitempty" json:"accountId,omitempty"`
	Bucket         string        `yaml:"bucket,omitempty" json:"bucket,omitempty"`
	Region         string        `yaml:"region,omitempty" json:"region,omitempty"`
	Endpoint       string        `yaml:"endpoint,omitempty" json:"endpoint,omitempty"`
	ForcePathStyle bool          `yaml:"forcePathStyle,omitempty" json:"forcePathStyle,omitempty"`
	Repo           string        `yaml:"repo,omitempty" json:"repo,omitempty"`
	Namespace      string        `yaml:"namespace,omitempty" json:"namespace,omitempty"`
	Branch         string        `yaml:"branch,omitempty" json:"branch,omitempty"`
	Path           string        `yaml:"path,omitempty" json:"path,omitempty"`
	Prefix         string        `yaml:"prefix,omitempty" json:"prefix,omitempty"`
	Auth           *ArtifactAuth `yaml:"auth,omitempty" json:"auth,omitempty"`
}

// EffectivePrefix returns the normalized key/directory prefix ceiling (default "state/").
func (s ArtifactStore) EffectivePrefix() string {
	p := strings.TrimSpace(s.Prefix)
	if p == "" {
		return "state/"
	}
	return p
}

// EffectiveBranch returns the configured Git branch or "main".
func (s ArtifactStore) EffectiveBranch() string {
	if strings.TrimSpace(s.Branch) != "" {
		return strings.TrimSpace(s.Branch)
	}
	return "main"
}

// ArtifactAuth configures secret-provider URI references and temporary key exchange for an ArtifactStore.
type ArtifactAuth struct {
	Type                 string `yaml:"type" json:"type"`
	TTL                  string `yaml:"ttl,omitempty" json:"ttl,omitempty"`
	RoleARN              string `yaml:"roleArn,omitempty" json:"roleArn,omitempty"`
	APITokenRef          string `yaml:"apiTokenRef,omitempty" json:"apiTokenRef,omitempty"`
	ParentAccessKeyIDRef string `yaml:"parentAccessKeyIdRef,omitempty" json:"parentAccessKeyIdRef,omitempty"`
	AccessKeyIDRef       string `yaml:"accessKeyIdRef,omitempty" json:"accessKeyIdRef,omitempty"`
	SecretAccessKeyRef   string `yaml:"secretAccessKeyRef,omitempty" json:"secretAccessKeyRef,omitempty"`
	ServiceAccountKeyRef string `yaml:"serviceAccountKeyRef,omitempty" json:"serviceAccountKeyRef,omitempty"`
	TargetServiceAccount string `yaml:"targetServiceAccount,omitempty" json:"targetServiceAccount,omitempty"`
	TokenRef             string `yaml:"tokenRef,omitempty" json:"tokenRef,omitempty"`
	AppID                string `yaml:"appId,omitempty" json:"appId,omitempty"`
	AppPrivateKeyRef     string `yaml:"appPrivateKeyRef,omitempty" json:"appPrivateKeyRef,omitempty"`
}

// AllowedArtifactStore pins an external artifact store target and prefix ceiling inside runner-policy.yaml.
type AllowedArtifactStore struct {
	Type   string `yaml:"type" json:"type"`
	Target string `yaml:"target" json:"target"`
	Prefix string `yaml:"prefix,omitempty" json:"prefix,omitempty"`
}

// Factory represents factory.yaml.
type Factory struct {
	SchemaVersion   string                    `yaml:"schemaVersion" json:"schemaVersion"`
	Name            string                    `yaml:"name" json:"name"`
	GitHub          GitHubConfig              `yaml:"github" json:"github"`
	SecretProviders map[string]SecretProvider `yaml:"-" json:"secretProviders,omitempty"`
	Projects        map[string]Project        `yaml:"projects" json:"projects"`
	Defaults        Defaults                  `yaml:"defaults" json:"defaults"`
	Mesh            *MeshConfig               `yaml:"mesh,omitempty" json:"mesh,omitempty"`
}

// GitHubConfig defines repository scope, actor allowlists, and PR rules.
type GitHubConfig struct {
	AppID            string  `yaml:"appId,omitempty" json:"appId,omitempty"`
	AppPrivateKeyRef string  `yaml:"appPrivateKeyRef,omitempty" json:"appPrivateKeyRef,omitempty"`
	AllowedActorIds  []int64 `yaml:"allowedActorIds" json:"allowedActorIds"`
	BranchPrefix     string  `yaml:"branchPrefix" json:"branchPrefix"`
	DraftPROnly      bool    `yaml:"draftPrOnly" json:"draftPrOnly"`
}

// SecretProvider defines one scoped credential backend loaded from secrets/<id>.yaml.
type SecretProvider struct {
	Description   string `yaml:"description,omitempty" json:"description,omitempty"`
	Type          string `yaml:"type" json:"type"`
	Vault         string `yaml:"vault,omitempty" json:"vault,omitempty"`
	File          string `yaml:"file,omitempty" json:"file,omitempty"`
	ServicePrefix string `yaml:"servicePrefix,omitempty" json:"servicePrefix,omitempty"`
	Prefix        string `yaml:"prefix,omitempty" json:"prefix,omitempty"`
	Region        string `yaml:"region,omitempty" json:"region,omitempty"`
	ProjectID     string `yaml:"projectId,omitempty" json:"projectId,omitempty"`
	Mount         string `yaml:"mount,omitempty" json:"mount,omitempty"`
	Address       string `yaml:"address,omitempty" json:"address,omitempty"`
	BaseDir       string `yaml:"-" json:"-"`
}

// TriggerDef represents one Cloudflare ingress webhook or UTC cron trigger in triggers/<id>.yaml.
type TriggerDef struct {
	ID               string      `yaml:"-" json:"-"`
	Type             string      `yaml:"type" json:"type"` // webhook | cron
	Enabled          *bool       `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Description      string      `yaml:"description,omitempty" json:"description,omitempty"`
	Cron             string      `yaml:"cron,omitempty" json:"cron,omitempty"`
	Provider         string      `yaml:"provider,omitempty" json:"provider,omitempty"` // generic | github
	Auth             WebhookAuth `yaml:"auth,omitempty" json:"auth,omitempty"`
	DeliveryIDHeader string      `yaml:"deliveryIdHeader,omitempty" json:"deliveryIdHeader,omitempty"`
	EventHeader      string      `yaml:"eventHeader,omitempty" json:"eventHeader,omitempty"`
	EventField       string      `yaml:"eventField,omitempty" json:"eventField,omitempty"`
	ExternalIDField  string      `yaml:"externalIdField,omitempty" json:"externalIdField,omitempty"`
	RateLimitPerHour int         `yaml:"rateLimitPerHour,omitempty" json:"rateLimitPerHour,omitempty"`
}

// IsEnabled returns true unless explicitly disabled in triggers/<id>.yaml.
func (t TriggerDef) IsEnabled() bool {
	if t.Enabled == nil {
		return true
	}
	return *t.Enabled
}

// WebhookAuth configures signature or bearer token verification on Cloudflare.
type WebhookAuth struct {
	Type            string `yaml:"type,omitempty" json:"type"`
	SecretBinding   string `yaml:"secretBinding,omitempty" json:"secretBinding,omitempty"`
	SignatureHeader string `yaml:"signatureHeader,omitempty" json:"signatureHeader,omitempty"`
	SignaturePrefix string `yaml:"signaturePrefix,omitempty" json:"signaturePrefix,omitempty"`
	AuthHeader      string `yaml:"authHeader,omitempty" json:"authHeader,omitempty"`
}

// Project defines a managed target repository and its explicit secret allowlist.
type Project struct {
	Repo           string                `yaml:"repo" json:"repo"`
	DefaultRuntime string                `yaml:"defaultRuntime" json:"defaultRuntime"`
	Secrets        map[string]SecretSpec `yaml:"secrets,omitempty" json:"secrets,omitempty"`
}

// SecretSpec represents a secret reference URI and its injection mode.
type SecretSpec struct {
	Ref    string `yaml:"ref" json:"ref"`
	Inject string `yaml:"inject" json:"inject"`
}

// UnmarshalYAML accepts either shorthand `"<provider>://<path>"` or `{ref, inject}`.
func (s *SecretSpec) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		s.Ref = strings.TrimSpace(value.Value)
		s.Inject = "env"
		return nil
	}
	type rawSecretSpec SecretSpec
	var parsed rawSecretSpec
	if err := value.Decode(&parsed); err != nil {
		return err
	}
	if parsed.Inject == "" {
		parsed.Inject = "env"
	}
	*s = SecretSpec(parsed)
	return nil
}

// ParseSecretURI splits `<provider-id>://<path>` into provider ID and path.
func ParseSecretURI(uri string) (providerID, path string, err error) {
	idx := strings.Index(uri, "://")
	if idx <= 0 {
		return "", "", fmt.Errorf("invalid secret URI %q: expected <provider-id>://<path>", uri)
	}
	providerID = uri[:idx]
	path = uri[idx+3:]
	if strings.TrimSpace(path) == "" {
		return "", "", fmt.Errorf("invalid secret URI %q: empty path", uri)
	}
	return providerID, path, nil
}

// Defaults sets factory-wide runtime defaults.
type Defaults struct {
	Harness           string `yaml:"harness" json:"harness"`
	Timeout           string `yaml:"timeout" json:"timeout"`
	MaxConcurrentRuns int    `yaml:"maxConcurrentRuns" json:"maxConcurrentRuns"`
}

// MeshConfig configures optional Tailscale/Headscale management networking.
type MeshConfig struct {
	ControlURL    string `yaml:"controlUrl" json:"controlUrl"`
	OperatorGroup string `yaml:"operatorGroup,omitempty" json:"operatorGroup,omitempty"`
}

// Runtime represents runtimes/<name>.yaml.
type Runtime struct {
	Name         string                   `yaml:"-" json:"-"`
	Description  string                   `yaml:"description,omitempty" json:"description,omitempty"`
	Location     string                   `yaml:"location" json:"location"`
	OS           string                   `yaml:"os" json:"os"`
	Arch         string                   `yaml:"arch" json:"arch"`
	Slots        int                      `yaml:"slots" json:"slots"`
	Isolation    string                   `yaml:"isolation" json:"isolation"`
	RunnerLabels []string                 `yaml:"runnerLabels" json:"runnerLabels"`
	Harnesses    map[string]HarnessConfig `yaml:"harnesses" json:"harnesses"`
	Projects     []string                 `yaml:"projects" json:"projects"`
	SSH          *SSHConfig               `yaml:"ssh,omitempty" json:"ssh,omitempty"`
}

// HarnessConfig defines a CLI coding agent available on a runtime.
type HarnessConfig struct {
	Adapter     string   `yaml:"adapter,omitempty" json:"adapter,omitempty"`
	Command     string   `yaml:"command" json:"command"`
	AuthMode    string   `yaml:"authMode" json:"authMode"`
	SandboxMode string   `yaml:"sandboxMode" json:"sandboxMode"`
	Model       string   `yaml:"model,omitempty" json:"model,omitempty"`
	Args        []string `yaml:"args,omitempty" json:"args,omitempty"`
	PromptMode  string   `yaml:"promptMode,omitempty" json:"promptMode,omitempty"`
}

// EffectiveAdapter returns the explicit adapter override when set, otherwise the harness key.
func (h HarnessConfig) EffectiveAdapter(harnessKey string) string {
	if strings.TrimSpace(h.Adapter) != "" {
		return h.Adapter
	}
	return harnessKey
}

// SSHConfig optionally specifies transport details for `osf runtime bootstrap`.
type SSHConfig struct {
	Host      string `yaml:"host,omitempty" json:"host,omitempty"`
	User      string `yaml:"user,omitempty" json:"user,omitempty"`
	Transport string `yaml:"transport,omitempty" json:"transport,omitempty"`
}

// Automation represents automations/<name>.md.
type Automation struct {
	ID                  string                 `yaml:"-" json:"-"`
	Enabled             *bool                  `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Project             string                 `yaml:"project" json:"project"`
	Runtime             string                 `yaml:"runtime,omitempty" json:"runtime,omitempty"`
	Harness             string                 `yaml:"harness,omitempty" json:"harness,omitempty"`
	Concurrency         string                 `yaml:"concurrency" json:"concurrency"`
	Timeout             string                 `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	ApprovalEnvironment string                 `yaml:"approvalEnvironment,omitempty" json:"approvalEnvironment,omitempty"`
	TrustCloudflareHMAC bool                   `yaml:"trustCloudflareHmac,omitempty" json:"trustCloudflareHmac,omitempty"`
	Triggers            []Trigger              `yaml:"triggers" json:"triggers"`
	Checks              []AutomationCheck      `yaml:"checks,omitempty" json:"checks,omitempty"`
	Review              *AutomationReview      `yaml:"review,omitempty" json:"review,omitempty"`
	Retry               *AutomationRetry       `yaml:"retry,omitempty" json:"retry,omitempty"`
	State               *AutomationStateConfig `yaml:"state,omitempty" json:"state,omitempty"`
	Prompt              string                 `yaml:"-" json:"-"`
}

// AutomationRetry configures Cloudflare Ingress guard retry caps, cooldown backoff, and circuit breakers.
type AutomationRetry struct {
	MaxAttempts             int    `yaml:"maxAttempts,omitempty" json:"maxAttempts,omitempty"`
	Cooldown                string `yaml:"cooldown,omitempty" json:"cooldown,omitempty"`
	CircuitBreakerThreshold int    `yaml:"circuitBreakerThreshold,omitempty" json:"circuitBreakerThreshold,omitempty"`
}

// AutomationStateConfig configures opt-in persistent cross-run state for cursors and artifact paths.
type AutomationStateConfig struct {
	Enabled          bool   `yaml:"enabled" json:"enabled"`
	Artifacts        string `yaml:"artifacts,omitempty" json:"artifacts,omitempty"`
	AttachMode       string `yaml:"attachMode,omitempty" json:"attachMode,omitempty"`
	Branch           string `yaml:"branch,omitempty" json:"branch,omitempty"`
	MaxBytes         int    `yaml:"maxBytes,omitempty" json:"maxBytes,omitempty"`
	PersistArtifacts bool   `yaml:"persistArtifacts,omitempty" json:"persistArtifacts,omitempty"`
	ArtifactMaxBytes int    `yaml:"artifactMaxBytes,omitempty" json:"artifactMaxBytes,omitempty"`
}

// EffectiveAttachMode returns "sync" or "presigned-read".
func (s AutomationStateConfig) EffectiveAttachMode() string {
	if strings.TrimSpace(s.AttachMode) != "" {
		return strings.TrimSpace(s.AttachMode)
	}
	return "sync"
}

// EffectivePersistArtifacts returns true when persistArtifacts is set or an external artifacts store is attached.
func (s AutomationStateConfig) EffectivePersistArtifacts() bool {
	return s.PersistArtifacts || strings.TrimSpace(s.Artifacts) != ""
}

// EffectiveBranch returns the configured orphan branch or the default "osf-state".
func (s AutomationStateConfig) EffectiveBranch() string {
	if strings.TrimSpace(s.Branch) != "" {
		return strings.TrimSpace(s.Branch)
	}
	return "osf-state"
}

// EffectiveMaxBytes returns the configured state envelope limit or 64 KiB.
func (s AutomationStateConfig) EffectiveMaxBytes() int {
	if s.MaxBytes > 0 {
		return s.MaxBytes
	}
	return 65536
}

// EffectiveArtifactMaxBytes returns the configured artifact byte ceiling or 1 MiB.
func (s AutomationStateConfig) EffectiveArtifactMaxBytes() int {
	if s.ArtifactMaxBytes > 0 {
		return s.ArtifactMaxBytes
	}
	return 1048576
}

// AutomationCheck defines a deterministic post-agent verification step run as osf-agent.
type AutomationCheck struct {
	Name     string `yaml:"name,omitempty" json:"name,omitempty"`
	Command  string `yaml:"command" json:"command"`
	Timeout  string `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Required *bool  `yaml:"required,omitempty" json:"required,omitempty"`
}

// IsRequired returns true unless explicitly set to false.
func (c AutomationCheck) IsRequired() bool {
	if c.Required == nil {
		return true
	}
	return *c.Required
}

// DisplayName returns the check's label or its command when Name is unset.
func (c AutomationCheck) DisplayName() string {
	if strings.TrimSpace(c.Name) != "" {
		return c.Name
	}
	return c.Command
}

// UnmarshalYAML accepts either a shell command string shorthand or {name?, command, timeout?, required?}.
func (c *AutomationCheck) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		c.Command = strings.TrimSpace(value.Value)
		return nil
	}
	type rawAutomationCheck AutomationCheck
	var parsed rawAutomationCheck
	if err := value.Decode(&parsed); err != nil {
		return err
	}
	parsed.Name = strings.TrimSpace(parsed.Name)
	parsed.Command = strings.TrimSpace(parsed.Command)
	parsed.Timeout = strings.TrimSpace(parsed.Timeout)
	*c = AutomationCheck(parsed)
	return nil
}

// AutomationReview defines an optional read-only cross-harness review pass before PR creation.
type AutomationReview struct {
	Harness              string `yaml:"harness" json:"harness"`
	Prompt               string `yaml:"prompt,omitempty" json:"prompt,omitempty"`
	Timeout              string `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	FailOnRequestChanges bool   `yaml:"failOnRequestChanges,omitempty" json:"failOnRequestChanges,omitempty"`
}

// IsEnabled returns true unless explicitly disabled in frontmatter.
func (a Automation) IsEnabled() bool {
	if a.Enabled == nil {
		return true
	}
	return *a.Enabled
}

// Trigger represents a named trigger subscription on an automation (`manual` or `triggers/<name>.yaml`).
type Trigger struct {
	Name   string `yaml:"name" json:"name,omitempty"`
	Event  string `yaml:"event,omitempty" json:"event,omitempty"`
	Label  string `yaml:"label,omitempty" json:"label,omitempty"`
	Type   string `yaml:"-" json:"type"`
	Source string `yaml:"-" json:"source,omitempty"`
	Cron   string `yaml:"-" json:"cron,omitempty"`
}

// UnmarshalYAML accepts either string shorthand (`"weekday-morning"` / `"manual"`) or `{name, event?, label?}`.
func (t *Trigger) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		t.Name = strings.TrimSpace(value.Value)
		if t.Name == "manual" {
			t.Type = "manual"
		}
		return nil
	}
	type rawTrigger struct {
		Name  string `yaml:"name"`
		Event string `yaml:"event,omitempty"`
		Label string `yaml:"label,omitempty"`
	}
	var parsed rawTrigger
	if err := value.Decode(&parsed); err != nil {
		return err
	}
	t.Name = strings.TrimSpace(parsed.Name)
	t.Event = strings.TrimSpace(parsed.Event)
	t.Label = strings.TrimSpace(parsed.Label)
	if t.Name == "manual" {
		t.Type = "manual"
	}
	return nil
}

// Skill represents skills/<slug>/SKILL.md.
type Skill struct {
	Slug        string
	Dir         string
	Name        string
	Description string
	Body        string
}

// SkillFrontmatter holds required SKILL.md YAML frontmatter fields.
type SkillFrontmatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

// RunnerPolicy represents host-immutable /etc/osf/runner-policy.yaml.
type RunnerPolicy struct {
	SchemaVersion         string                          `yaml:"schemaVersion" json:"schemaVersion"`
	RuntimeName           string                          `yaml:"runtimeName" json:"runtimeName"`
	ControlRepo           string                          `yaml:"controlRepo,omitempty" json:"controlRepo,omitempty"`
	AllowedRepos          []string                        `yaml:"allowedRepos" json:"allowedRepos"`
	AllowedActorIds       []int64                         `yaml:"allowedActorIds" json:"allowedActorIds"`
	AllowedHarnesses      map[string]string               `yaml:"allowedHarnesses" json:"allowedHarnesses"`
	WorkdirRoot           string                          `yaml:"workdirRoot" json:"workdirRoot"`
	BranchPrefix          string                          `yaml:"branchPrefix" json:"branchPrefix"`
	DraftPROnly           bool                            `yaml:"draftPrOnly" json:"draftPrOnly"`
	SpecSHA256            string                          `yaml:"specSha256,omitempty" json:"specSha256,omitempty"`
	AllowedArtifactStores map[string]AllowedArtifactStore `yaml:"allowedArtifactStores,omitempty" json:"allowedArtifactStores,omitempty"`
}

// Manifest is the compiled deterministic routing and cron schedule table for Cloudflare.
type Manifest struct {
	SchemaVersion   string               `json:"schemaVersion"`
	FactoryName     string               `json:"factoryName"`
	SpecSHA256      string               `json:"specSha256,omitempty"`
	AllowedActorIds []int64              `json:"allowedActorIds"`
	Webhooks        []ManifestWebhook    `json:"webhooks"`
	Triggers        []ManifestTriggerDef `json:"triggers,omitempty"`
	Runtimes        []ManifestRuntime    `json:"runtimes,omitempty"`
	Projects        []ManifestProject    `json:"projects,omitempty"`
	Inventory       *ManifestInventory   `json:"inventory,omitempty"`
	Routes          []ManifestRoute      `json:"routes"`
	CronJobs        []ManifestCron       `json:"cronJobs"`
	Automations     []ManifestAutomation `json:"automations,omitempty"`
}

// ManifestTriggerDef compiles non-secret trigger inventory metadata (enabled and disabled).
type ManifestTriggerDef struct {
	ID               string `json:"id"`
	Type             string `json:"type"`
	Enabled          bool   `json:"enabled"`
	Description      string `json:"description,omitempty"`
	Provider         string `json:"provider,omitempty"`
	AuthType         string `json:"authType,omitempty"`
	SecretBinding    string `json:"secretBinding,omitempty"`
	Cron             string `json:"cron,omitempty"`
	RateLimitPerHour int    `json:"rateLimitPerHour,omitempty"`
}

// ManifestRuntimeHarness exposes only the non-sensitive harness name and authMode.
type ManifestRuntimeHarness struct {
	Name     string `json:"name"`
	AuthMode string `json:"authMode"`
}

// ManifestRuntime exposes non-secret runtime capacity, labels, and allowlisted projects (no SSH/commands).
type ManifestRuntime struct {
	Name         string                   `json:"name"`
	Description  string                   `json:"description,omitempty"`
	Location     string                   `json:"location"`
	OS           string                   `json:"os"`
	Arch         string                   `json:"arch"`
	Slots        int                      `json:"slots"`
	Isolation    string                   `json:"isolation"`
	RunnerLabels []string                 `json:"runnerLabels"`
	Harnesses    []ManifestRuntimeHarness `json:"harnesses"`
	Projects     []string                 `json:"projects"`
}

// ManifestProject exposes project repository mapping and secret count (zero secret names/URIs).
type ManifestProject struct {
	ID             string `json:"id"`
	Repo           string `json:"repo"`
	DefaultRuntime string `json:"defaultRuntime"`
	SecretCount    int    `json:"secretCount"`
}

// ManifestInventory summarizes zero-knowledge factory counts and global skill slugs.
type ManifestInventory struct {
	SecretProvidersCount int      `json:"secretProvidersCount"`
	SecretProviderTypes  []string `json:"secretProviderTypes"`
	ProjectSecretsCount  int      `json:"projectSecretsCount"`
	GlobalSkills         []string `json:"globalSkills"`
	AllowedActorsCount   int      `json:"allowedActorsCount"`
	ArtifactStoresCount  int      `json:"artifactStoresCount,omitempty"`
	ArtifactStoreTypes   []string `json:"artifactStoreTypes,omitempty"`
}

// ManifestWebhook compiles non-secret Cloudflare ingress verification metadata.
type ManifestWebhook struct {
	ID               string              `json:"id"`
	Provider         string              `json:"provider"`
	Auth             ManifestWebhookAuth `json:"auth"`
	DeliveryIDHeader string              `json:"deliveryIdHeader,omitempty"`
	EventHeader      string              `json:"eventHeader,omitempty"`
	EventField       string              `json:"eventField,omitempty"`
	ExternalIDField  string              `json:"externalIdField,omitempty"`
	RateLimitPerHour int                 `json:"rateLimitPerHour,omitempty"`
}

// ManifestWebhookAuth compiles Cloudflare Worker secret binding metadata for one webhook.
type ManifestWebhookAuth struct {
	Type            string `json:"type"`
	SecretBinding   string `json:"secretBinding"`
	SignatureHeader string `json:"signatureHeader,omitempty"`
	SignaturePrefix string `json:"signaturePrefix,omitempty"`
	AuthHeader      string `json:"authHeader,omitempty"`
}

// ManifestRetry compiles zero-secret operational retry/circuit-breaker limits for Cloudflare IngressGuardDO.
type ManifestRetry struct {
	MaxAttempts             int   `json:"maxAttempts,omitempty"`
	CooldownMs              int64 `json:"cooldownMs,omitempty"`
	CircuitBreakerThreshold int   `json:"circuitBreakerThreshold,omitempty"`
}

// ManifestAutomation captures non-secret inventory metadata for all declared automations.
type ManifestAutomation struct {
	ID                  string         `json:"id"`
	Enabled             bool           `json:"enabled"`
	Project             string         `json:"project"`
	Repo                string         `json:"repo"`
	Runtime             string         `json:"runtime"`
	Harness             string         `json:"harness"`
	Concurrency         string         `json:"concurrency"`
	Timeout             string         `json:"timeout"`
	ApprovalEnvironment string         `json:"approvalEnvironment,omitempty"`
	TrustCloudflareHMAC bool           `json:"trustCloudflareHmac,omitempty"`
	Retry               *ManifestRetry `json:"retry,omitempty"`
	StateEnabled        bool           `json:"stateEnabled,omitempty"`
	Triggers            []Trigger      `json:"triggers"`
}

// ManifestRoute maps one webhook trigger to an automation and runtime.
type ManifestRoute struct {
	AutomationID string         `json:"automationId"`
	Project      string         `json:"project"`
	Repo         string         `json:"repo"`
	Source       string         `json:"source"`
	Provider     string         `json:"provider"`
	Event        string         `json:"event,omitempty"`
	Label        string         `json:"label,omitempty"`
	Runtime      string         `json:"runtime"`
	Concurrency  string         `json:"concurrency"`
	Retry        *ManifestRetry `json:"retry,omitempty"`
}

// ManifestCron maps one UTC cron trigger to an automation and runtime.
type ManifestCron struct {
	AutomationID string         `json:"automationId"`
	Project      string         `json:"project"`
	Repo         string         `json:"repo"`
	Cron         string         `json:"cron"`
	TriggerName  string         `json:"triggerName,omitempty"`
	Runtime      string         `json:"runtime"`
	Concurrency  string         `json:"concurrency"`
	Retry        *ManifestRetry `json:"retry,omitempty"`
}
