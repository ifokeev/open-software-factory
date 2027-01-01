package doctor

import (
	"context"
	"fmt"
	"strings"

	"github.com/ifokeev/open-software-factory/internal/artifacts"
	"github.com/ifokeev/open-software-factory/internal/secrets"
	"github.com/ifokeev/open-software-factory/internal/spec"
	"github.com/ifokeev/open-software-factory/internal/state"
)

// CheckArtifacts validates declared artifacts/*.yaml stores, flags unused stores, optionally runs
// read-only live temp-key probes (`ProbeProviders`), and optionally runs the zero-cloud SigV4 shim (`LocalShim`).
func CheckArtifacts(ctx context.Context, tree *spec.FactoryTree, opts Options) []Finding {
	var out []Finding

	if opts.LocalShim {
		if err := artifacts.RunLocalShimSmokeTest(ctx); err != nil {
			out = append(out, Finding{
				Scope:       ScopeArtifacts,
				Check:       "artifacts.local_shim",
				Status:      StatusFail,
				Message:     fmt.Sprintf("local S3 SigV4 shim smoke test failed: %v", err),
				Remediation: "Check loopback networking and SigV4 implementation.",
			})
		} else {
			out = append(out, Finding{
				Scope:   ScopeArtifacts,
				Check:   "artifacts.local_shim",
				Status:  StatusPass,
				Message: "Local S3 SigV4 shim passed Save -> Load -> StageArtifacts -> PresignReadURLs -> GET -> Reset.",
			})
		}
	}

	if tree == nil {
		return out
	}

	if len(tree.ArtifactStores) == 0 {
		out = append(out, Finding{
			Scope:   ScopeArtifacts,
			Check:   "artifacts.inventory",
			Status:  StatusPass,
			Message: "No external artifacts/*.yaml stores declared (automations default to orphan git-branch).",
		})
		return out
	}

	usedStores := make(map[string]bool)
	for _, auto := range tree.Automations {
		if !auto.IsEnabled() || auto.State == nil || !auto.State.Enabled {
			continue
		}
		if id := strings.TrimSpace(auto.State.Artifacts); id != "" {
			usedStores[id] = true
		}
	}

	reg := secrets.NewDefaultRegistry(nil)
	for _, storeID := range spec.SortedKeys(tree.ArtifactStores) {
		st := tree.ArtifactStores[storeID]
		fileRef := "artifacts/" + storeID + ".yaml"

		if !usedStores[storeID] {
			out = append(out, Finding{
				Scope:       ScopeArtifacts,
				Check:       "artifacts.unused_store",
				Status:      StatusWarn,
				File:        fileRef,
				Message:     fmt.Sprintf("artifact store %q (%s) is not referenced by any enabled automation", storeID, st.Type),
				Remediation: fmt.Sprintf("Set `state.artifacts: %s` in an automation or remove unused store config.", storeID),
			})
		} else {
			out = append(out, Finding{
				Scope:   ScopeArtifacts,
				Check:   "artifacts.config",
				Status:  StatusPass,
				File:    fileRef,
				Message: fmt.Sprintf("Artifact store %q (%s, prefix=%q) validated.", storeID, st.Type, st.EffectivePrefix()),
			})
		}

		if opts.ProbeProviders {
			resStore, err := artifacts.ResolveStore(ctx, artifacts.ResolveOptions{
				Factory:         tree.Factory,
				StoreID:         storeID,
				StoreSpec:       st,
				SecretsRegistry: reg,
			})
			if err != nil {
				out = append(out, Finding{
					Scope:       ScopeArtifacts,
					Check:       "artifacts.probe",
					Status:      StatusFail,
					File:        fileRef,
					Message:     fmt.Sprintf("failed to initialize read-only credentials for store %q (%s) (value redacted)", storeID, st.Type),
					Remediation: "Verify referenced secrets/<provider>.yaml credentials and auth settings, then re-run `osf doctor artifacts --probe`.",
				})
				continue
			}
			if prober, ok := resStore.Store.(state.ProbeStore); ok {
				if err := prober.Probe(ctx, "", ""); err != nil {
					out = append(out, Finding{
						Scope:       ScopeArtifacts,
						Check:       "artifacts.probe",
						Status:      StatusFail,
						File:        fileRef,
						Message:     fmt.Sprintf("read-only probe failed for store %q (%s)", storeID, st.Type),
						Remediation: "Verify IAM/R2/GCP/GitHub permissions and bucket/prefix configuration.",
					})
					continue
				}
			}
			out = append(out, Finding{
				Scope:   ScopeArtifacts,
				Check:   "artifacts.probe",
				Status:  StatusPass,
				File:    fileRef,
				Message: fmt.Sprintf("Read-only probe succeeded for store %q (%s).", storeID, st.Type),
			})
		}
	}
	return out
}
