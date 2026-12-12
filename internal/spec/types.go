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
	RootDir     string
	Factory     Factory
	Runtimes    map[string]Runtime
	Automations map[string]Automation
	Skills      map[string]Skill
}

// Factory represents factory.yaml.
type Factory struct {
	SchemaVersion   string                    `yaml:"schemaVersion" json:"schemaVersion"`
	Name            string                    `yaml:"name" json:"name"`
	GitHub          GitHubConfig              `yaml:"github" json:"github"`
	SecretProviders map[string]SecretProvider `yaml:"secretProviders" json:"secretProviders"`
	Projects        map[string]Project        `yaml:"projects" json:"projects"`
	Defaults        Defaults                  `yaml:"defaults" json:"defaults"`
	Mesh            *MeshConfig               `yaml:"mesh,omitempty" json:"mesh,omitempty"`
}

// GitHubConfig defines repository scope, actor allowlists, and PR rules.
type GitHubConfig struct {
	AppID           string  `yaml:"appId,omitempty" json:"appId,omitempty"`
	AppPrivateKeyRef string `yaml:"appPrivateKeyRef,omitempty" json:"appPrivateKeyRef,omitempty"`
	AllowedActorIds []int64 `yaml:"allowedActorIds" json:"allowedActorIds"`
	BranchPrefix    string  `yaml:"branchPrefix" json:"branchPrefix"`
	DraftPROnly     bool    `yaml:"draftPrOnly" json:"draftPrOnly"`
}

// SecretProvider defines one scoped credential backend in factory.yaml.
type SecretProvider struct {
	Type          string `yaml:"type" json:"type"`
	Vault         string `yaml:"vault,omitempty" json:"vault,omitempty"`
	File          string `yaml:"file,omitempty" json:"file,omitempty"`
	ServicePrefix string `yaml:"servicePrefix,omitempty" json:"servicePrefix,omitempty"`
	Prefix        string `yaml:"prefix,omitempty" json:"prefix,omitempty"`
	Region        string `yaml:"region,omitempty" json:"region,omitempty"`
	ProjectID     string `yaml:"projectId,omitempty" json:"projectId,omitempty"`
	Mount         string `yaml:"mount,omitempty" json:"mount,omitempty"`
	Address       string `yaml:"address,omitempty" json:"address,omitempty"`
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
	Command     string `yaml:"command" json:"command"`
	AuthMode    string `yaml:"authMode" json:"authMode"`
	SandboxMode string `yaml:"sandboxMode" json:"sandboxMode"`
	Model       string `yaml:"model,omitempty" json:"model,omitempty"`
}

// SSHConfig optionally specifies transport details for `osf runtime bootstrap`.
type SSHConfig struct {
	Host      string `yaml:"host,omitempty" json:"host,omitempty"`
	User      string `yaml:"user,omitempty" json:"user,omitempty"`
	Transport string `yaml:"transport,omitempty" json:"transport,omitempty"`
}

// Automation represents automations/<name>.md.
type Automation struct {
	ID                  string    `yaml:"-" json:"-"`
	Enabled             *bool     `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Project             string    `yaml:"project" json:"project"`
	Runtime             string    `yaml:"runtime,omitempty" json:"runtime,omitempty"`
	Harness             string    `yaml:"harness,omitempty" json:"harness,omitempty"`
	Concurrency         string    `yaml:"concurrency" json:"concurrency"`
	Timeout             string    `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	ApprovalEnvironment string    `yaml:"approvalEnvironment,omitempty" json:"approvalEnvironment,omitempty"`
	Triggers            []Trigger `yaml:"triggers" json:"triggers"`
	Prompt              string    `yaml:"-" json:"-"`
}

// IsEnabled returns true unless explicitly disabled in frontmatter.
func (a Automation) IsEnabled() bool {
	if a.Enabled == nil {
		return true
	}
	return *a.Enabled
}

// Trigger represents one cron, github, or manual trigger on an automation.
type Trigger struct {
	Type  string `yaml:"type" json:"type"`
	Cron  string `yaml:"cron,omitempty" json:"cron,omitempty"`
	Event string `yaml:"event,omitempty" json:"event,omitempty"`
	Label string `yaml:"label,omitempty" json:"label,omitempty"`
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
	SchemaVersion    string            `yaml:"schemaVersion" json:"schemaVersion"`
	RuntimeName      string            `yaml:"runtimeName" json:"runtimeName"`
	ControlRepo      string            `yaml:"controlRepo,omitempty" json:"controlRepo,omitempty"`
	AllowedRepos     []string          `yaml:"allowedRepos" json:"allowedRepos"`
	AllowedActorIds  []int64           `yaml:"allowedActorIds" json:"allowedActorIds"`
	AllowedHarnesses map[string]string `yaml:"allowedHarnesses" json:"allowedHarnesses"`
	WorkdirRoot      string            `yaml:"workdirRoot" json:"workdirRoot"`
	BranchPrefix     string            `yaml:"branchPrefix" json:"branchPrefix"`
	DraftPROnly      bool              `yaml:"draftPrOnly" json:"draftPrOnly"`
	SpecSHA256       string            `yaml:"specSha256,omitempty" json:"specSha256,omitempty"`
}

// Manifest is the compiled deterministic routing and cron schedule table for Cloudflare.
type Manifest struct {
	SchemaVersion   string               `json:"schemaVersion"`
	FactoryName     string               `json:"factoryName"`
	AllowedActorIds []int64              `json:"allowedActorIds"`
	Routes          []ManifestRoute      `json:"routes"`
	CronJobs        []ManifestCron       `json:"cronJobs"`
	Automations     []ManifestAutomation `json:"automations,omitempty"`
}

// ManifestAutomation captures non-secret inventory metadata for all declared automations.
type ManifestAutomation struct {
	ID                  string    `json:"id"`
	Enabled             bool      `json:"enabled"`
	Project             string    `json:"project"`
	Repo                string    `json:"repo"`
	Runtime             string    `json:"runtime"`
	Harness             string    `json:"harness"`
	Concurrency         string    `json:"concurrency"`
	Timeout             string    `json:"timeout"`
	ApprovalEnvironment string    `json:"approvalEnvironment,omitempty"`
	Triggers            []Trigger `json:"triggers"`
}

// ManifestRoute maps one GitHub event trigger to an automation and runtime.
type ManifestRoute struct {
	AutomationID string `json:"automationId"`
	Project      string `json:"project"`
	Repo         string `json:"repo"`
	Event        string `json:"event"`
	Label        string `json:"label,omitempty"`
	Runtime      string `json:"runtime"`
	Concurrency  string `json:"concurrency"`
}

// ManifestCron maps one UTC cron trigger to an automation and runtime.
type ManifestCron struct {
	AutomationID string `json:"automationId"`
	Project      string `json:"project"`
	Repo         string `json:"repo"`
	Cron         string `json:"cron"`
	Runtime      string `json:"runtime"`
	Concurrency  string `json:"concurrency"`
}
