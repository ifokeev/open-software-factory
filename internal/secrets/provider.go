package secrets

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ifokeev/open-software-factory/internal/spec"
)

// SecretProvider resolves one `<provider-id>://<path>` secret reference within its config ceiling.
type SecretProvider interface {
	Type() string
	Resolve(ctx context.Context, cfg spec.SecretProvider, path string) (string, error)
}

// CmdRunner abstracts external CLI execution (`op`, `sops`, `security`, etc.) for testability.
type CmdRunner interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

type execCmdRunner struct{}

func (execCmdRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s %s failed: %s", name, strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
}

// Registry maps provider types (`1password`, `sops`, etc.) to driver implementations.
type Registry struct {
	providers map[string]SecretProvider
}

// NewDefaultRegistry creates a Registry populated with all built-in SecretProviders.
func NewDefaultRegistry(runner CmdRunner) *Registry {
	if runner == nil {
		runner = execCmdRunner{}
	}
	r := &Registry{providers: make(map[string]SecretProvider)}
	r.Register(&OnePasswordProvider{Runner: runner})
	r.Register(&SopsProvider{Runner: runner})
	r.Register(&OSKeychainProvider{Runner: runner})
	r.Register(&EnvProvider{})
	r.Register(&AWSSecretsProvider{Runner: runner})
	r.Register(&BitwardenProvider{Runner: runner})
	r.Register(&VaultProvider{Runner: runner})
	r.Register(&GCPSecretsProvider{Runner: runner})
	return r
}

// Register adds or replaces a SecretProvider driver in the Registry.
func (r *Registry) Register(p SecretProvider) {
	r.providers[p.Type()] = p
}

// ResolveURI resolves a single `<provider-id>://<path>` URI strictly within its declared provider ceiling.
func (r *Registry) ResolveURI(ctx context.Context, factory spec.Factory, uri string) (string, error) {
	providerID, secretPath, err := spec.ParseSecretURI(uri)
	if err != nil {
		return "", err
	}
	cfg, ok := factory.SecretProviders[providerID]
	if !ok {
		return "", fmt.Errorf("undeclared secretProvider %q", providerID)
	}
	driver, ok := r.providers[cfg.Type]
	if !ok {
		return "", fmt.Errorf("unsupported secretProvider type %q", cfg.Type)
	}
	return driver.Resolve(ctx, cfg, secretPath)
}

// ResolvedSecrets holds injected environment variables, raw secret values for redaction,
// and an explicit cleanup callback for ephemeral `inject: file` tmp files.
type ResolvedSecrets struct {
	Env      map[string]string
	ByKey    map[string]string
	Files    []string
	tempRoot string
}

// Cleanup zeroes and removes any ephemeral `inject: file` secret files created for a run.
func (rs *ResolvedSecrets) Cleanup() {
	if rs == nil {
		return
	}
	for _, f := range rs.Files {
		if info, err := os.Stat(f); err == nil && info.Size() > 0 {
			zeros := make([]byte, info.Size())
			_ = os.WriteFile(f, zeros, 0o600)
		}
		_ = os.Remove(f)
	}
	if rs.tempRoot != "" {
		_ = os.RemoveAll(rs.tempRoot)
	}
}

// ResolveProjectSecrets resolves ONLY the explicitly allowlisted secrets on the target project.
func (r *Registry) ResolveProjectSecrets(
	ctx context.Context,
	factory spec.Factory,
	projectID string,
	ephemeralDir string,
) (*ResolvedSecrets, error) {
	proj, ok := factory.Projects[projectID]
	if !ok {
		return nil, fmt.Errorf("unknown project %q", projectID)
	}

	res := &ResolvedSecrets{
		Env:   make(map[string]string),
		ByKey: make(map[string]string),
	}

	if len(proj.Secrets) == 0 {
		return res, nil
	}

	if ephemeralDir != "" {
		res.tempRoot = filepath.Join(ephemeralDir, "osf-secrets")
		if err := os.MkdirAll(res.tempRoot, 0o700); err != nil {
			return nil, fmt.Errorf("create ephemeral secrets dir: %w", err)
		}
	}

	for _, envKey := range spec.SortedKeys(proj.Secrets) {
		sec := proj.Secrets[envKey]
		providerID, path, err := spec.ParseSecretURI(sec.Ref)
		if err != nil {
			res.Cleanup()
			return nil, fmt.Errorf("secret %q: %w", envKey, err)
		}
		cfg, ok := factory.SecretProviders[providerID]
		if !ok {
			res.Cleanup()
			return nil, fmt.Errorf("secret %q references undeclared secretProvider %q", envKey, providerID)
		}
		driver, ok := r.providers[cfg.Type]
		if !ok {
			res.Cleanup()
			return nil, fmt.Errorf("unsupported secretProvider type %q", cfg.Type)
		}

		val, err := driver.Resolve(ctx, cfg, path)
		if err != nil {
			res.Cleanup()
			return nil, fmt.Errorf("resolve secret %q (%s): %w", envKey, providerID, err)
		}
		res.ByKey[envKey] = val

		switch sec.Inject {
		case "", "env":
			res.Env[envKey] = val
		case "file":
			root := res.tempRoot
			if root == "" {
				var err error
				root, err = os.MkdirTemp("", "osf-secrets-*")
				if err != nil {
					res.Cleanup()
					return nil, fmt.Errorf("create temp secrets dir: %w", err)
				}
				res.tempRoot = root
			}
			secFile := filepath.Join(root, envKey)
			if err := os.WriteFile(secFile, []byte(val), 0o600); err != nil {
				res.Cleanup()
				return nil, fmt.Errorf("write ephemeral secret file for %q: %w", envKey, err)
			}
			res.Files = append(res.Files, secFile)
			res.Env[envKey] = secFile
		default:
			res.Cleanup()
			return nil, fmt.Errorf("secret %q has invalid inject mode %q", envKey, sec.Inject)
		}
	}

	return res, nil
}
