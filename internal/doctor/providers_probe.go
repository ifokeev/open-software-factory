package doctor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/spec"
)

// CheckProviders verifies declared secret provider prerequisites (CLI binaries, SOPS file
// presence, local env variable bindings) and GitHub control config without revealing secret values.
func CheckProviders(ctx context.Context, tree *spec.FactoryTree, opts Options) []Finding {
	lookPath := opts.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	lookupEnv := opts.LookupEnv
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	runProbe := opts.RunProbeCmd
	if runProbe == nil {
		runProbe = func(probeCtx context.Context, name string, args ...string) error {
			cmd := exec.CommandContext(probeCtx, name, args...)
			return cmd.Run()
		}
	}

	var out []Finding

	// 1. Check placeholder actor ID & GitHub App ref completeness.
	if len(tree.Factory.GitHub.AllowedActorIds) == 1 && tree.Factory.GitHub.AllowedActorIds[0] == 12345 {
		out = append(out, Finding{
			Scope:       ScopeProviders,
			Check:       "github.allowed_actors",
			Status:      StatusWarn,
			File:        "factory.yaml",
			Message:     "github.allowedActorIds still uses starter placeholder 12345",
			Remediation: "Replace 12345 with your numeric GitHub user ID (`gh api user --jq .id`).",
		})
	} else {
		out = append(out, Finding{
			Scope:   ScopeProviders,
			Check:   "github.allowed_actors",
			Status:  StatusPass,
			File:    "factory.yaml",
			Message: fmt.Sprintf("%d allowed GitHub actor ID(s) configured.", len(tree.Factory.GitHub.AllowedActorIds)),
		})
	}

	if (tree.Factory.GitHub.AppID == "") != (tree.Factory.GitHub.AppPrivateKeyRef == "") {
		out = append(out, Finding{
			Scope:       ScopeProviders,
			Check:       "github.app_config",
			Status:      StatusWarn,
			File:        "factory.yaml",
			Message:     "github.appId and github.appPrivateKeyRef are only partially configured",
			Remediation: "Set both github.appId and github.appPrivateKeyRef before running `--clone-and-pr` on a VM.",
		})
	}

	// 2. Check every declared secret provider in secrets/*.yaml.
	for _, id := range spec.SortedKeys(tree.Factory.SecretProviders) {
		sp := tree.Factory.SecretProviders[id]
		fileRef := "secrets/" + id + ".yaml"

		switch sp.Type {
		case "env":
			referenced := collectProviderSecretPaths(tree.Factory, id)
			missing := 0
			for _, path := range referenced {
				normalized := strings.ToUpper(strings.NewReplacer("/", "_", "-", "_", ".", "_").Replace(strings.TrimPrefix(path, "/")))
				envName := sp.Prefix + normalized
				if _, ok := lookupEnv(envName); !ok {
					missing++
					out = append(out, Finding{
						Scope:       ScopeProviders,
						Check:       "provider.env",
						Status:      StatusWarn,
						File:        fileRef,
						Message:     fmt.Sprintf("provider %q references env variable %s which is unset in this shell", id, envName),
						Remediation: fmt.Sprintf("Export %s in this shell or /etc/osf/env on the runner VM.", envName),
					})
				}
			}
			if missing == 0 {
				out = append(out, Finding{
					Scope:   ScopeProviders,
					Check:   "provider.env",
					Status:  StatusPass,
					File:    fileRef,
					Message: fmt.Sprintf("env provider %q (%s*) has %d referenced variable(s) satisfied.", id, sp.Prefix, len(referenced)),
				})
			}

		case "sops":
			sopsFile := sp.File
			if !filepath.IsAbs(sopsFile) && tree.RootDir != "" {
				sopsFile = filepath.Join(tree.RootDir, sopsFile)
			}
			if _, statErr := os.Stat(sopsFile); statErr != nil {
				out = append(out, Finding{
					Scope:       ScopeProviders,
					Check:       "provider.sops",
					Status:      StatusFail,
					File:        fileRef,
					Message:     fmt.Sprintf("sops provider %q target file %q does not exist", id, sp.File),
					Remediation: fmt.Sprintf("Create and encrypt %s with SOPS.", sp.File),
				})
				continue
			}
			if _, pathErr := lookPath("sops"); pathErr != nil {
				out = append(out, Finding{
					Scope:       ScopeProviders,
					Check:       "provider.sops",
					Status:      StatusWarn,
					File:        fileRef,
					Message:     fmt.Sprintf("sops provider %q target file exists, but `sops` binary was not found on PATH", id),
					Remediation: "Install `sops` (and age keys on the runner VM) before running workflows.",
				})
				continue
			}
			out = append(out, Finding{
				Scope:   ScopeProviders,
				Check:   "provider.sops",
				Status:  StatusPass,
				File:    fileRef,
				Message: fmt.Sprintf("sops provider %q file %q present and `sops` binary available.", id, sp.File),
			})

		case "1password":
			out = append(out, checkCLIBackedProvider(ctx, lookPath, runProbe, opts.ProbeProviders, fileRef, "1password", id, "op", []string{"vault", "get", sp.Vault, "--format", "json"}))

		case "os-keychain":
			bin := "secret-tool"
			if runtime.GOOS == "darwin" {
				bin = "security"
			}
			out = append(out, checkCLIBackedProvider(ctx, lookPath, runProbe, false, fileRef, "os-keychain", id, bin, nil))

		case "aws-secrets-manager":
			out = append(out, checkCLIBackedProvider(ctx, lookPath, runProbe, opts.ProbeProviders, fileRef, "aws-secrets-manager", id, "aws", []string{"sts", "get-caller-identity"}))

		case "bitwarden":
			out = append(out, checkCLIBackedProvider(ctx, lookPath, runProbe, opts.ProbeProviders, fileRef, "bitwarden", id, "bws", []string{"secret", "list", sp.ProjectID, "--output", "json"}))

		case "vault":
			out = append(out, checkCLIBackedProvider(ctx, lookPath, runProbe, opts.ProbeProviders, fileRef, "vault", id, "vault", []string{"token", "lookup"}))

		case "gcp-secret-manager":
			out = append(out, checkCLIBackedProvider(ctx, lookPath, runProbe, opts.ProbeProviders, fileRef, "gcp-secret-manager", id, "gcloud", []string{"secrets", "list", "--project=" + sp.ProjectID, "--limit=1"}))
		}
	}

	return out
}

func checkCLIBackedProvider(
	ctx context.Context,
	lookPath func(string) (string, error),
	runProbe func(context.Context, string, ...string) error,
	probe bool,
	fileRef, providerType, id, bin string,
	probeArgs []string,
) Finding {
	if _, err := lookPath(bin); err != nil {
		return Finding{
			Scope:       ScopeProviders,
			Check:       "provider." + providerType,
			Status:      StatusWarn,
			File:        fileRef,
			Message:     fmt.Sprintf("%s provider %q requires `%s` CLI, which is not installed on this host", providerType, id, bin),
			Remediation: fmt.Sprintf("Install `%s` on the runner VM (local dev environments can skip if VM-only).", bin),
		}
	}
	if probe && len(probeArgs) > 0 {
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := runProbe(probeCtx, bin, probeArgs...); err != nil {
			return Finding{
				Scope:       ScopeProviders,
				Check:       "provider." + providerType,
				Status:      StatusFail,
				File:        fileRef,
				Message:     fmt.Sprintf("%s provider %q live probe via `%s` failed: %v", providerType, id, bin, err),
				Remediation: fmt.Sprintf("Verify `%s` credentials / authentication on this host.", bin),
			}
		}
		return Finding{
			Scope:   ScopeProviders,
			Check:   "provider." + providerType,
			Status:  StatusPass,
			File:    fileRef,
			Message: fmt.Sprintf("%s provider %q verified live via `%s`.", providerType, id, bin),
		}
	}
	return Finding{
		Scope:   ScopeProviders,
		Check:   "provider." + providerType,
		Status:  StatusPass,
		File:    fileRef,
		Message: fmt.Sprintf("%s provider %q binary `%s` available on PATH.", providerType, id, bin),
	}
}

func collectProviderSecretPaths(factory spec.Factory, providerID string) []string {
	seen := make(map[string]struct{})
	var paths []string
	addURI := func(uri string) {
		pID, path, err := spec.ParseSecretURI(uri)
		if err != nil || pID != providerID {
			return
		}
		if _, exists := seen[path]; !exists {
			seen[path] = struct{}{}
			paths = append(paths, path)
		}
	}

	if factory.GitHub.AppPrivateKeyRef != "" {
		addURI(factory.GitHub.AppPrivateKeyRef)
	}
	for _, projID := range spec.SortedKeys(factory.Projects) {
		proj := factory.Projects[projID]
		for _, k := range spec.SortedKeys(proj.Secrets) {
			addURI(proj.Secrets[k].Ref)
		}
	}
	return paths
}
