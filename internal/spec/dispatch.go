package spec

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var externalIDPattern = regexp.MustCompile(`^[a-zA-Z0-9._:/-]{1,128}$`)

// DispatchRequest describes incoming workflow_dispatch inputs to validate and plan.
type DispatchRequest struct {
	AutomationID    string
	Repo            string
	TriggerType     string // manual | webhook | cron
	WebhookSource   string
	Event           string
	Label           string
	ExternalID      string
	ActorID         int64
	ItemNumber      int
	RuntimeOverride string
}

// DispatchPlan is the validated execution plan emitted by `osf resolve-dispatch`.
type DispatchPlan struct {
	AutomationID     string   `json:"automationId"`
	Project          string   `json:"project"`
	Repo             string   `json:"repo"`
	Runtime          string   `json:"runtime"`
	RunnerLabels     []string `json:"runnerLabels"`
	RunnerLabelsJSON string   `json:"runnerLabelsJson"`
	Harness          string   `json:"harness"`
	WebhookSource    string   `json:"webhookSource,omitempty"`
	WebhookProvider  string   `json:"webhookProvider,omitempty"`
	ExternalID       string   `json:"externalId,omitempty"`
	Concurrency      string   `json:"concurrency"`
	ConcurrencyGroup string   `json:"concurrencyGroup"`
	CancelInProgress bool     `json:"cancelInProgress"`
	ApprovalEnv      string   `json:"approvalEnv"`
	EffectiveActorID int64    `json:"effectiveActorId"`
	Timeout          string   `json:"timeout"`
}

// ResolveDispatch validates a dispatch request against the signed FactoryTree and returns a deterministic DispatchPlan.
func ResolveDispatch(tree *FactoryTree, req DispatchRequest) (*DispatchPlan, error) {
	if tree == nil {
		return nil, fmt.Errorf("nil factory tree")
	}
	if strings.TrimSpace(req.AutomationID) == "" {
		return nil, fmt.Errorf("automationId is required")
	}
	if req.ExternalID != "" && !externalIDPattern.MatchString(req.ExternalID) {
		return nil, fmt.Errorf("externalId %q contains disallowed characters (expected ^[a-zA-Z0-9._:/-]{1,128}$)", req.ExternalID)
	}
	auto, ok := tree.Automations[req.AutomationID]
	if !ok {
		return nil, fmt.Errorf("unknown automation %q", req.AutomationID)
	}
	if !auto.IsEnabled() {
		return nil, fmt.Errorf("automation %q is disabled", req.AutomationID)
	}

	proj, ok := tree.Factory.Projects[auto.Project]
	if !ok {
		return nil, fmt.Errorf("automation %q references unknown project %q", req.AutomationID, auto.Project)
	}
	if req.Repo != "" && proj.Repo != req.Repo {
		return nil, fmt.Errorf("automation %q targets %q (%s), which does not match repo %q", req.AutomationID, auto.Project, proj.Repo, req.Repo)
	}

	triggerType := req.TriggerType
	if triggerType == "" {
		triggerType = "manual"
	}

	var effectiveActorID int64
	var webhookProvider string
	switch triggerType {
	case "manual":
		if !hasManualTrigger(auto) {
			return nil, fmt.Errorf("automation %q does not allow manual triggers", req.AutomationID)
		}
		if req.ActorID <= 0 || !slices.Contains(tree.Factory.GitHub.AllowedActorIds, req.ActorID) {
			return nil, fmt.Errorf("actorId %d is not in github.allowedActorIds", req.ActorID)
		}
		effectiveActorID = req.ActorID
	case "webhook":
		if strings.TrimSpace(req.WebhookSource) == "" {
			return nil, fmt.Errorf("webhookSource is required when triggerType is webhook")
		}
		td, ok := tree.Triggers[req.WebhookSource]
		if !ok || td.Type != "webhook" {
			return nil, fmt.Errorf("unknown webhook trigger %q (expected triggers/%s.yaml with type: webhook)", req.WebhookSource, req.WebhookSource)
		}
		if !td.IsEnabled() {
			return nil, fmt.Errorf("webhook trigger %q is disabled", req.WebhookSource)
		}
		if !hasWebhookTrigger(auto, req.WebhookSource, td.Provider, req.Event, req.Label) {
			return nil, fmt.Errorf("automation %q does not allow webhook trigger %q (event=%q, label=%q)", req.AutomationID, req.WebhookSource, req.Event, req.Label)
		}
		webhookProvider = td.Provider
		switch td.Provider {
		case "github":
			if req.Event == "" {
				return nil, fmt.Errorf("event is required for github webhook trigger %q", req.WebhookSource)
			}
			if req.ActorID <= 0 || !slices.Contains(tree.Factory.GitHub.AllowedActorIds, req.ActorID) {
				return nil, fmt.Errorf("actorId %d is not in github.allowedActorIds", req.ActorID)
			}
			effectiveActorID = req.ActorID
		case "generic":
			if auto.ApprovalEnvironment == "" && !auto.TrustCloudflareHMAC {
				return nil, fmt.Errorf("automation %q uses generic webhook trigger %q without approvalEnvironment or trustCloudflareHmac", req.AutomationID, req.WebhookSource)
			}
			if req.ActorID > 0 {
				if !slices.Contains(tree.Factory.GitHub.AllowedActorIds, req.ActorID) {
					return nil, fmt.Errorf("actorId %d is not in github.allowedActorIds", req.ActorID)
				}
				effectiveActorID = req.ActorID
			} else {
				effectiveActorID = tree.Factory.GitHub.AllowedActorIds[0]
			}
		default:
			return nil, fmt.Errorf("unsupported webhook provider %q", td.Provider)
		}
	case "cron":
		if !hasEnabledCronTrigger(tree, auto) {
			return nil, fmt.Errorf("automation %q does not have an enabled cron trigger", req.AutomationID)
		}
		if req.ActorID > 0 {
			if !slices.Contains(tree.Factory.GitHub.AllowedActorIds, req.ActorID) {
				return nil, fmt.Errorf("actorId %d is not in github.allowedActorIds", req.ActorID)
			}
			effectiveActorID = req.ActorID
		} else {
			effectiveActorID = tree.Factory.GitHub.AllowedActorIds[0]
		}
	default:
		return nil, fmt.Errorf("unsupported triggerType %q (expected manual, webhook, or cron)", triggerType)
	}

	rtName := auto.Runtime
	if rtName == "" {
		rtName = proj.DefaultRuntime
	}
	if req.RuntimeOverride != "" {
		rtName = req.RuntimeOverride
	}
	rt, ok := tree.Runtimes[rtName]
	if !ok {
		return nil, fmt.Errorf("unknown runtime %q", rtName)
	}
	if !slices.Contains(rt.Projects, auto.Project) {
		return nil, fmt.Errorf("project %q is not in runtime %q allowlist", auto.Project, rtName)
	}

	harnessName := auto.Harness
	if harnessName == "" {
		harnessName = tree.Factory.Defaults.Harness
	}
	if _, ok := rt.Harnesses[harnessName]; !ok {
		return nil, fmt.Errorf("harness %q is not configured on runtime %q", harnessName, rtName)
	}

	timeout := auto.Timeout
	if timeout == "" {
		timeout = tree.Factory.Defaults.Timeout
	}

	labelsJSON, err := json.Marshal(rt.RunnerLabels)
	if err != nil {
		return nil, err
	}

	concurrencyKey := fmt.Sprintf("osf-%s-%s-%d", proj.Repo, req.AutomationID, req.ItemNumber)
	if req.ItemNumber == 0 && req.ExternalID != "" {
		concurrencyKey = fmt.Sprintf("osf-%s-%s-%s", proj.Repo, req.AutomationID, req.ExternalID)
	}

	return &DispatchPlan{
		AutomationID:     req.AutomationID,
		Project:          auto.Project,
		Repo:             proj.Repo,
		Runtime:          rtName,
		RunnerLabels:     rt.RunnerLabels,
		RunnerLabelsJSON: string(labelsJSON),
		Harness:          harnessName,
		WebhookSource:    req.WebhookSource,
		WebhookProvider:  webhookProvider,
		ExternalID:       req.ExternalID,
		Concurrency:      auto.Concurrency,
		ConcurrencyGroup: concurrencyKey,
		CancelInProgress: auto.Concurrency == "cancel",
		ApprovalEnv:      auto.ApprovalEnvironment,
		EffectiveActorID: effectiveActorID,
		Timeout:          timeout,
	}, nil
}

func hasManualTrigger(auto Automation) bool {
	for _, t := range auto.Triggers {
		if t.Name == "manual" || t.Type == "manual" {
			return true
		}
	}
	return false
}

func hasEnabledCronTrigger(tree *FactoryTree, auto Automation) bool {
	for _, t := range auto.Triggers {
		if t.Name == "manual" {
			continue
		}
		if td, ok := tree.Triggers[t.Name]; ok && td.Type == "cron" && td.IsEnabled() {
			return true
		}
	}
	return false
}

func hasWebhookTrigger(auto Automation, source, provider, event, label string) bool {
	for _, t := range auto.Triggers {
		trigSource := t.Name
		if trigSource == "" {
			trigSource = t.Source
		}
		if (t.Type != "" && t.Type != "webhook") || trigSource != source {
			continue
		}
		if provider == "github" {
			if t.Event != event {
				continue
			}
			if t.Label != "" && label != "" && t.Label != label {
				continue
			}
			return true
		}
		// Generic webhooks: if trigger specifies event, require exact match; if empty, allow any event.
		if t.Event != "" && t.Event != event {
			continue
		}
		return true
	}
	return false
}
