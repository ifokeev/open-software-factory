package spec

import (
	"encoding/json"
	"fmt"
	"sort"
)

// CompileManifest builds a deterministic Manifest (routes + cron schedules + allowedActorIds)
// for the Cloudflare Ingress Bridge. Only enabled automations are emitted, and zero secrets are included.
func CompileManifest(tree *FactoryTree) (*Manifest, error) {
	if tree == nil {
		return nil, fmt.Errorf("nil factory tree")
	}

	actorIDs := append([]int64(nil), tree.Factory.GitHub.AllowedActorIds...)
	sort.Slice(actorIDs, func(i, j int) bool { return actorIDs[i] < actorIDs[j] })

	manifest := &Manifest{
		SchemaVersion:   SchemaVersion,
		FactoryName:     tree.Factory.Name,
		AllowedActorIds: actorIDs,
		Routes:          make([]ManifestRoute, 0),
		CronJobs:        make([]ManifestCron, 0),
	}

	for _, autoID := range SortedKeys(tree.Automations) {
		auto := tree.Automations[autoID]
		if !auto.IsEnabled() {
			continue
		}
		proj := tree.Factory.Projects[auto.Project]
		rtName := auto.Runtime
		if rtName == "" {
			rtName = proj.DefaultRuntime
		}
		for _, trig := range auto.Triggers {
			switch trig.Type {
			case "github":
				manifest.Routes = append(manifest.Routes, ManifestRoute{
					AutomationID: autoID,
					Project:      auto.Project,
					Repo:         proj.Repo,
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
					Cron:         trig.Cron,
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
