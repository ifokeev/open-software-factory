package spec

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// DispatchRequest describes incoming workflow_dispatch inputs to validate and plan.
type DispatchRequest struct {
	AutomationID    string
	Repo            string
	TriggerType     string // manual | github | cron
	Event           string
	Label           string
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
	switch triggerType {
	case "manual":
		if !hasTriggerKind(auto, "manual", "", "") {
			return nil, fmt.Errorf("automation %q does not allow manual triggers", req.AutomationID)
		}
		if req.ActorID <= 0 || !slices.Contains(tree.Factory.GitHub.AllowedActorIds, req.ActorID) {
			return nil, fmt.Errorf("actorId %d is not in github.allowedActorIds", req.ActorID)
		}
		effectiveActorID = req.ActorID
	case "github":
		if req.Event == "" {
			return nil, fmt.Errorf("event is required when triggerType is github")
		}
		if !hasTriggerKind(auto, "github", req.Event, req.Label) {
			return nil, fmt.Errorf("automation %q does not allow github event %q (label=%q)", req.AutomationID, req.Event, req.Label)
		}
		if req.ActorID <= 0 || !slices.Contains(tree.Factory.GitHub.AllowedActorIds, req.ActorID) {
			return nil, fmt.Errorf("actorId %d is not in github.allowedActorIds", req.ActorID)
		}
		effectiveActorID = req.ActorID
	case "cron":
		if !hasTriggerKind(auto, "cron", "", "") {
			return nil, fmt.Errorf("automation %q does not allow cron triggers", req.AutomationID)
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
		return nil, fmt.Errorf("unsupported triggerType %q (expected manual, github, or cron)", triggerType)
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

	return &DispatchPlan{
		AutomationID:     req.AutomationID,
		Project:          auto.Project,
		Repo:             proj.Repo,
		Runtime:          rtName,
		RunnerLabels:     rt.RunnerLabels,
		RunnerLabelsJSON: string(labelsJSON),
		Harness:          harnessName,
		Concurrency:      auto.Concurrency,
		ConcurrencyGroup: fmt.Sprintf("osf-%s-%s-%d", proj.Repo, req.AutomationID, req.ItemNumber),
		CancelInProgress: auto.Concurrency == "cancel",
		ApprovalEnv:      auto.ApprovalEnvironment,
		EffectiveActorID: effectiveActorID,
		Timeout:          timeout,
	}, nil
}

func hasTriggerKind(auto Automation, kind, event, label string) bool {
	for _, t := range auto.Triggers {
		if t.Type != kind {
			continue
		}
		if kind == "github" {
			if t.Event != event {
				continue
			}
			if t.Label != "" && label != "" && t.Label != label {
				continue
			}
		}
		return true
	}
	return false
}
