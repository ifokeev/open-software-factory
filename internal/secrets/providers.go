package secrets

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ifokeev/open-software-factory/internal/spec"
)

func sanitizeRelativePath(path string) (string, error) {
	trimmed := strings.TrimSpace(path)
	trimmed = strings.TrimPrefix(trimmed, "/")
	if trimmed == "" {
		return "", fmt.Errorf("empty secret path")
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("invalid path segment in secret reference %q", path)
		}
	}
	return trimmed, nil
}

// OnePasswordProvider resolves secrets via `op read`, locked strictly to cfg.Vault.
type OnePasswordProvider struct {
	Runner CmdRunner
}

func (*OnePasswordProvider) Type() string { return "1password" }

func (p *OnePasswordProvider) Resolve(ctx context.Context, cfg spec.SecretProvider, path string) (string, error) {
	if strings.TrimSpace(cfg.Vault) == "" {
		return "", fmt.Errorf("1password provider requires vault")
	}
	clean, err := sanitizeRelativePath(path)
	if err != nil {
		return "", err
	}
	uri := fmt.Sprintf("op://%s/%s", cfg.Vault, clean)
	out, err := p.Runner.Run(ctx, "op", "read", "--no-newline", uri)
	if err != nil {
		return "", err
	}
	return out, nil
}

// SopsProvider resolves encrypted values from cfg.File via `sops -d --extract`.
type SopsProvider struct {
	Runner CmdRunner
}

func (*SopsProvider) Type() string { return "sops" }

func (p *SopsProvider) Resolve(ctx context.Context, cfg spec.SecretProvider, path string) (string, error) {
	if strings.TrimSpace(cfg.File) == "" {
		return "", fmt.Errorf("sops provider requires file")
	}
	sopsFile := cfg.File
	if !filepath.IsAbs(sopsFile) && strings.TrimSpace(cfg.BaseDir) != "" {
		absBase, err := filepath.Abs(cfg.BaseDir)
		if err != nil {
			return "", fmt.Errorf("resolve sops base dir: %w", err)
		}
		joined := filepath.Clean(filepath.Join(absBase, sopsFile))
		rel, err := filepath.Rel(absBase, joined)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("sops file %q escapes factory root", cfg.File)
		}
		sopsFile = joined
	}
	clean, err := sanitizeRelativePath(path)
	if err != nil {
		return "", err
	}
	var extract strings.Builder
	for _, seg := range strings.Split(clean, "/") {
		escaped := strings.ReplaceAll(seg, `"`, `\"`)
		extract.WriteString(fmt.Sprintf(`["%s"]`, escaped))
	}
	out, err := p.Runner.Run(ctx, "sops", "-d", "--extract", extract.String(), sopsFile)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(out, "\r\n"), nil
}

// OSKeychainProvider resolves secrets from macOS Keychain (`security`) or Linux Secret Service (`secret-tool`),
// scoped strictly under cfg.ServicePrefix.
type OSKeychainProvider struct {
	Runner CmdRunner
	OS     string // optional override for tests; defaults to runtime.GOOS
}

func (*OSKeychainProvider) Type() string { return "os-keychain" }

func (p *OSKeychainProvider) Resolve(ctx context.Context, cfg spec.SecretProvider, path string) (string, error) {
	if strings.TrimSpace(cfg.ServicePrefix) == "" {
		return "", fmt.Errorf("os-keychain provider requires servicePrefix")
	}
	clean, err := sanitizeRelativePath(path)
	if err != nil {
		return "", err
	}
	parts := strings.SplitN(clean, "/", 2)
	service := cfg.ServicePrefix + "-" + parts[0]
	account := "default"
	if len(parts) == 2 && parts[1] != "" {
		account = parts[1]
	}

	targetOS := p.OS
	if targetOS == "" {
		targetOS = runtime.GOOS
	}

	var out string
	switch targetOS {
	case "darwin":
		out, err = p.Runner.Run(ctx, "security", "find-generic-password", "-s", service, "-a", account, "-w")
	case "linux":
		out, err = p.Runner.Run(ctx, "secret-tool", "lookup", "service", service, "account", account)
	default:
		return "", fmt.Errorf("os-keychain provider is unsupported on OS %q", targetOS)
	}
	if err != nil {
		return "", err
	}
	return strings.TrimRight(out, "\r\n"), nil
}

// EnvProvider resolves host environment variables scoped strictly by cfg.Prefix.
type EnvProvider struct {
	LookupEnv func(string) (string, bool)
}

func (*EnvProvider) Type() string { return "env" }

func (p *EnvProvider) Resolve(_ context.Context, cfg spec.SecretProvider, path string) (string, error) {
	if strings.TrimSpace(cfg.Prefix) == "" {
		return "", fmt.Errorf("env provider requires prefix")
	}
	clean, err := sanitizeRelativePath(path)
	if err != nil {
		return "", err
	}
	normalized := strings.ToUpper(strings.NewReplacer("/", "_", "-", "_", ".", "_").Replace(clean))
	envName := cfg.Prefix + normalized

	lookup := p.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	val, ok := lookup(envName)
	if !ok {
		return "", fmt.Errorf("environment variable %q is not set", envName)
	}
	return val, nil
}

// AWSSecretsProvider resolves secrets from AWS Secrets Manager scoped by cfg.Region and cfg.Prefix.
type AWSSecretsProvider struct {
	Runner CmdRunner
}

func (*AWSSecretsProvider) Type() string { return "aws-secrets-manager" }

func (p *AWSSecretsProvider) Resolve(ctx context.Context, cfg spec.SecretProvider, path string) (string, error) {
	if strings.TrimSpace(cfg.Region) == "" || strings.TrimSpace(cfg.Prefix) == "" {
		return "", fmt.Errorf("aws-secrets-manager provider requires region and prefix")
	}
	clean, err := sanitizeRelativePath(path)
	if err != nil {
		return "", err
	}
	secretID := cfg.Prefix + clean
	out, err := p.Runner.Run(ctx, "aws", "secretsmanager", "get-secret-value",
		"--region", cfg.Region,
		"--secret-id", secretID,
		"--query", "SecretString",
		"--output", "text",
	)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(out, "\r\n"), nil
}

// BitwardenProvider resolves secrets from Bitwarden Secrets Manager (`bws`), scoped strictly to cfg.ProjectID.
type BitwardenProvider struct {
	Runner CmdRunner
}

func (*BitwardenProvider) Type() string { return "bitwarden" }

func (p *BitwardenProvider) Resolve(ctx context.Context, cfg spec.SecretProvider, path string) (string, error) {
	if strings.TrimSpace(cfg.ProjectID) == "" {
		return "", fmt.Errorf("bitwarden provider requires projectId")
	}
	clean, err := sanitizeRelativePath(path)
	if err != nil {
		return "", err
	}

	out, err := p.Runner.Run(ctx, "bws", "secret", "list", cfg.ProjectID, "--output", "json")
	if err != nil {
		return "", err
	}
	var items []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		return "", fmt.Errorf("parse bws output: %w", err)
	}
	for _, it := range items {
		if it.Key == clean {
			return it.Value, nil
		}
	}
	return "", fmt.Errorf("bitwarden secret %q not found in project %q", clean, cfg.ProjectID)
}

// VaultProvider resolves KV v2 secrets from HashiCorp Vault (`vault kv get`), scoped to cfg.Mount + cfg.Prefix.
// Reference paths may specify `<path>#<field>` (defaults to field `value`).
type VaultProvider struct {
	Runner CmdRunner
}

func (*VaultProvider) Type() string { return "vault" }

func (p *VaultProvider) Resolve(ctx context.Context, cfg spec.SecretProvider, path string) (string, error) {
	if strings.TrimSpace(cfg.Mount) == "" || strings.TrimSpace(cfg.Prefix) == "" {
		return "", fmt.Errorf("vault provider requires mount and prefix")
	}
	secretPath, field, hasField := strings.Cut(path, "#")
	clean, err := sanitizeRelativePath(secretPath)
	if err != nil {
		return "", err
	}
	if !hasField || strings.TrimSpace(field) == "" {
		field = "value"
	}

	fullPath := strings.TrimRight(cfg.Prefix, "/") + "/" + clean
	args := []string{"kv", "get"}
	if strings.TrimSpace(cfg.Address) != "" {
		args = append(args, "-address="+cfg.Address)
	}
	args = append(args, "-mount="+cfg.Mount, "-field="+field, fullPath)
	out, err := p.Runner.Run(ctx, "vault", args...)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(out, "\r\n"), nil
}

// GCPSecretsProvider resolves secrets from GCP Secret Manager (`gcloud secrets versions access`), scoped to cfg.ProjectID + cfg.Prefix.
type GCPSecretsProvider struct {
	Runner CmdRunner
}

func (*GCPSecretsProvider) Type() string { return "gcp-secret-manager" }

func (p *GCPSecretsProvider) Resolve(ctx context.Context, cfg spec.SecretProvider, path string) (string, error) {
	if strings.TrimSpace(cfg.ProjectID) == "" || strings.TrimSpace(cfg.Prefix) == "" {
		return "", fmt.Errorf("gcp-secret-manager provider requires projectId and prefix")
	}
	clean, err := sanitizeRelativePath(path)
	if err != nil {
		return "", err
	}
	secretName := cfg.Prefix + strings.ReplaceAll(clean, "/", "-")
	out, err := p.Runner.Run(ctx, "gcloud", "secrets", "versions", "access", "latest",
		"--project="+cfg.ProjectID,
		"--secret="+secretName,
	)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(out, "\r\n"), nil
}
