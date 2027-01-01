package spec

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// ComputeTreeSHA256 hashes factory.yaml, secrets/*.yaml, triggers/*.yaml, runtimes/*.yaml,
// automations/*.md, and skills/*/SKILL.md in deterministic path order so drift between local
// policy, Cloudflare manifest.json, and Git control repo is detectable.
func ComputeTreeSHA256(rootDir string) (string, error) {
	var paths []string
	candidates := []string{
		filepath.Join(rootDir, "factory.yaml"),
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			paths = append(paths, p)
		}
	}
	for _, glob := range []string{
		filepath.Join(rootDir, "secrets", "*.yaml"),
		filepath.Join(rootDir, "triggers", "*.yaml"),
		filepath.Join(rootDir, "artifacts", "*.yaml"),
		filepath.Join(rootDir, "runtimes", "*.yaml"),
		filepath.Join(rootDir, "automations", "*.md"),
		filepath.Join(rootDir, "skills", "*", "SKILL.md"),
	} {
		matches, err := filepath.Glob(glob)
		if err != nil {
			return "", err
		}
		paths = append(paths, matches...)
	}
	sort.Strings(paths)

	h := sha256.New()
	for _, p := range paths {
		rel, err := filepath.Rel(rootDir, p)
		if err != nil {
			return "", err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return "", err
		}
		h.Write([]byte(filepath.ToSlash(rel)))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// CompileManifest builds a deterministic, strictly zero-knowledge Manifest for Cloudflare Ingress.
// Zero secret provider IDs, vaults, SOPS paths, URIs, SSH coordinates, or prompts are included.
func CompileManifest(tree *FactoryTree) (*Manifest, error) {
	if tree == nil {
		return nil, fmt.Errorf("nil factory tree")
	}
	hydrateAutomationTriggers(tree)

	actorIDs := append([]int64(nil), tree.Factory.GitHub.AllowedActorIds...)
	sort.Slice(actorIDs, func(i, j int) bool { return actorIDs[i] < actorIDs[j] })

	var specHash string
	if tree.RootDir != "" {
		if sum, err := ComputeTreeSHA256(tree.RootDir); err == nil {
			specHash = sum
		}
	}

	manifest := &Manifest{
		SchemaVersion:   SchemaVersion,
		FactoryName:     tree.Factory.Name,
		SpecSHA256:      specHash,
		AllowedActorIds: actorIDs,
		Webhooks:        make([]ManifestWebhook, 0),
		Triggers:        make([]ManifestTriggerDef, 0, len(tree.Triggers)),
		Runtimes:        make([]ManifestRuntime, 0, len(tree.Runtimes)),
		Projects:        make([]ManifestProject, 0, len(tree.Factory.Projects)),
		Routes:          make([]ManifestRoute, 0),
		CronJobs:        make([]ManifestCron, 0),
		Automations:     make([]ManifestAutomation, 0, len(tree.Automations)),
	}

	for _, trigID := range SortedKeys(tree.Triggers) {
		td := tree.Triggers[trigID]
		def := ManifestTriggerDef{
			ID:          trigID,
			Type:        td.Type,
			Enabled:     td.IsEnabled(),
			Description: td.Description,
		}
		if td.Type == "webhook" {
			authType := td.Auth.Type
			if authType == "" && td.Provider == "github" {
				authType = "hmac-sha256"
			}
			authHeader := td.Auth.AuthHeader
			if authType == "bearer" && authHeader == "" {
				authHeader = "Authorization"
			}
			def.Provider = td.Provider
			def.AuthType = authType
			def.SecretBinding = td.Auth.SecretBinding
			def.RateLimitPerHour = td.RateLimitPerHour

			if td.IsEnabled() {
				manifest.Webhooks = append(manifest.Webhooks, ManifestWebhook{
					ID:       trigID,
					Provider: td.Provider,
					Auth: ManifestWebhookAuth{
						Type:            authType,
						SecretBinding:   td.Auth.SecretBinding,
						SignatureHeader: td.Auth.SignatureHeader,
						SignaturePrefix: td.Auth.SignaturePrefix,
						AuthHeader:      authHeader,
					},
					DeliveryIDHeader: td.DeliveryIDHeader,
					EventHeader:      td.EventHeader,
					EventField:       td.EventField,
					ExternalIDField:  td.ExternalIDField,
					RateLimitPerHour: td.RateLimitPerHour,
				})
			}
		} else if td.Type == "cron" {
			def.Cron = td.Cron
		}
		manifest.Triggers = append(manifest.Triggers, def)
	}

	for _, rtName := range SortedKeys(tree.Runtimes) {
		rt := tree.Runtimes[rtName]
		harnesses := make([]ManifestRuntimeHarness, 0, len(rt.Harnesses))
		for _, hName := range SortedKeys(rt.Harnesses) {
			h := rt.Harnesses[hName]
			harnesses = append(harnesses, ManifestRuntimeHarness{
				Name:     hName,
				AuthMode: h.AuthMode,
			})
		}
		manifest.Runtimes = append(manifest.Runtimes, ManifestRuntime{
			Name:         rtName,
			Description:  rt.Description,
			Location:     rt.Location,
			OS:           rt.OS,
			Arch:         rt.Arch,
			Slots:        rt.Slots,
			Isolation:    rt.Isolation,
			RunnerLabels: append([]string(nil), rt.RunnerLabels...),
			Harnesses:    harnesses,
			Projects:     append([]string(nil), rt.Projects...),
		})
	}

	totalProjectSecrets := 0
	for _, projID := range SortedKeys(tree.Factory.Projects) {
		proj := tree.Factory.Projects[projID]
		secretCount := len(proj.Secrets)
		totalProjectSecrets += secretCount
		manifest.Projects = append(manifest.Projects, ManifestProject{
			ID:             projID,
			Repo:           proj.Repo,
			DefaultRuntime: proj.DefaultRuntime,
			SecretCount:    secretCount,
		})
	}

	providerTypeSet := make(map[string]struct{}, len(tree.Factory.SecretProviders))
	for _, sp := range tree.Factory.SecretProviders {
		if sp.Type != "" {
			providerTypeSet[sp.Type] = struct{}{}
		}
	}
	providerTypes := make([]string, 0, len(providerTypeSet))
	for t := range providerTypeSet {
		providerTypes = append(providerTypes, t)
	}
	sort.Strings(providerTypes)

	storeTypeSet := make(map[string]struct{}, len(tree.ArtifactStores))
	for _, st := range tree.ArtifactStores {
		if st.Type != "" {
			storeTypeSet[st.Type] = struct{}{}
		}
	}
	storeTypes := make([]string, 0, len(storeTypeSet))
	for t := range storeTypeSet {
		storeTypes = append(storeTypes, t)
	}
	sort.Strings(storeTypes)

	inv := &ManifestInventory{
		SecretProvidersCount: len(tree.Factory.SecretProviders),
		SecretProviderTypes:  providerTypes,
		ProjectSecretsCount:  totalProjectSecrets,
		GlobalSkills:         SortedKeys(tree.Skills),
		AllowedActorsCount:   len(actorIDs),
	}
	if len(tree.ArtifactStores) > 0 {
		inv.ArtifactStoresCount = len(tree.ArtifactStores)
		inv.ArtifactStoreTypes = storeTypes
	}
	manifest.Inventory = inv

	for _, autoID := range SortedKeys(tree.Automations) {
		auto := tree.Automations[autoID]
		proj := tree.Factory.Projects[auto.Project]
		rtName := auto.Runtime
		if rtName == "" {
			rtName = proj.DefaultRuntime
		}
		harnessName := auto.Harness
		if harnessName == "" {
			harnessName = tree.Factory.Defaults.Harness
		}
		timeoutStr := auto.Timeout
		if timeoutStr == "" {
			timeoutStr = tree.Factory.Defaults.Timeout
		}

		retryPolicy := compileManifestRetry(auto.Retry)

		manifest.Automations = append(manifest.Automations, ManifestAutomation{
			ID:                  autoID,
			Enabled:             auto.IsEnabled(),
			Project:             auto.Project,
			Repo:                proj.Repo,
			Runtime:             rtName,
			Harness:             harnessName,
			Concurrency:         auto.Concurrency,
			Timeout:             timeoutStr,
			ApprovalEnvironment: auto.ApprovalEnvironment,
			TrustCloudflareHMAC: auto.TrustCloudflareHMAC,
			Retry:               retryPolicy,
			StateEnabled:        auto.State != nil && auto.State.Enabled,
			Triggers:            append([]Trigger(nil), auto.Triggers...),
		})

		if !auto.IsEnabled() {
			continue
		}
		for _, trig := range auto.Triggers {
			if trig.Name == "manual" {
				continue
			}
			td, ok := tree.Triggers[trig.Name]
			if !ok || !td.IsEnabled() {
				continue
			}
			switch td.Type {
			case "webhook":
				manifest.Routes = append(manifest.Routes, ManifestRoute{
					AutomationID: autoID,
					Project:      auto.Project,
					Repo:         proj.Repo,
					Source:       trig.Name,
					Provider:     td.Provider,
					Event:        trig.Event,
					Label:        trig.Label,
					Runtime:      rtName,
					Concurrency:  auto.Concurrency,
					Retry:        retryPolicy,
				})
			case "cron":
				manifest.CronJobs = append(manifest.CronJobs, ManifestCron{
					AutomationID: autoID,
					Project:      auto.Project,
					Repo:         proj.Repo,
					Cron:         td.Cron,
					TriggerName:  trig.Name,
					Runtime:      rtName,
					Concurrency:  auto.Concurrency,
					Retry:        retryPolicy,
				})
			}
		}
	}

	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal manifest: %w", err)
	}
	if err := ValidateManifestJSON(raw); err != nil {
		return nil, fmt.Errorf("compiled manifest failed schema validation: %w", err)
	}
	return manifest, nil
}

func compileManifestRetry(r *AutomationRetry) *ManifestRetry {
	if r == nil {
		return nil
	}
	var cooldownMs int64
	if r.Cooldown != "" {
		if d, err := time.ParseDuration(r.Cooldown); err == nil && d > 0 {
			cooldownMs = d.Milliseconds()
		}
	}
	if r.MaxAttempts == 0 && cooldownMs == 0 && r.CircuitBreakerThreshold == 0 {
		return nil
	}
	return &ManifestRetry{
		MaxAttempts:             r.MaxAttempts,
		CooldownMs:              cooldownMs,
		CircuitBreakerThreshold: r.CircuitBreakerThreshold,
	}
}
