package spec

import (
	"encoding/json"
	"fmt"
	"sort"
)

// CompileManifest builds a deterministic Manifest (webhooks + routes + cron schedules + allowedActorIds)
// for the Cloudflare Ingress Bridge. Only enabled automations/triggers are emitted, and zero secrets are included.
func CompileManifest(tree *FactoryTree) (*Manifest, error) {
	if tree == nil {
		return nil, fmt.Errorf("nil factory tree")
	}
	hydrateAutomationTriggers(tree)

	actorIDs := append([]int64(nil), tree.Factory.GitHub.AllowedActorIds...)
	sort.Slice(actorIDs, func(i, j int) bool { return actorIDs[i] < actorIDs[j] })

	manifest := &Manifest{
		SchemaVersion:   SchemaVersion,
		FactoryName:     tree.Factory.Name,
		AllowedActorIds: actorIDs,
		Webhooks:        make([]ManifestWebhook, 0),
		Routes:          make([]ManifestRoute, 0),
		CronJobs:        make([]ManifestCron, 0),
		Automations:     make([]ManifestAutomation, 0, len(tree.Automations)),
	}

	for _, trigID := range SortedKeys(tree.Triggers) {
		td := tree.Triggers[trigID]
		if td.Type != "webhook" || !td.IsEnabled() {
			continue
		}
		authType := td.Auth.Type
		if authType == "" && td.Provider == "github" {
			authType = "hmac-sha256"
		}
		authHeader := td.Auth.AuthHeader
		if authType == "bearer" && authHeader == "" {
			authHeader = "Authorization"
		}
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
