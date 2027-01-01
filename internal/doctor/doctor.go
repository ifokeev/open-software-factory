package doctor

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/bootstrap"
	"github.com/ifokeev/open-software-factory/internal/spec"
	"github.com/ifokeev/open-software-factory/internal/status"
)

// Status classifies a single doctor check outcome.
type Status string

const (
	StatusPass Status = "pass"
	StatusWarn Status = "warn"
	StatusFail Status = "fail"
)

// Scope selects which subset of preflight checks `osf doctor` runs.
type Scope string

const (
	ScopeAll       Scope = "all"
	ScopeSecrets   Scope = "secrets"
	ScopeProviders Scope = "providers"
	ScopeArtifacts Scope = "artifacts"
	ScopeIngress   Scope = "ingress"
	ScopeRuntimes  Scope = "runtimes"
)

// ParseScope normalizes a CLI/API scope argument. Empty defaults to ScopeAll.
func ParseScope(raw string) (Scope, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "all":
		return ScopeAll, nil
	case "secrets":
		return ScopeSecrets, nil
	case "providers", "vaults":
		return ScopeProviders, nil
	case "artifacts", "stores":
		return ScopeArtifacts, nil
	case "ingress":
		return ScopeIngress, nil
	case "runtimes":
		return ScopeRuntimes, nil
	default:
		return "", fmt.Errorf("unknown doctor scope %q (expected all, secrets, providers, artifacts, ingress, or runtimes)", raw)
	}
}

// Finding is a single value-free diagnostic emitted by `osf doctor`.
type Finding struct {
	Scope       Scope  `json:"scope"`
	Check       string `json:"check"`
	Status      Status `json:"status"`
	File        string `json:"file,omitempty"`
	Line        int    `json:"line,omitempty"`
	Message     string `json:"message"`
	Remediation string `json:"remediation,omitempty"`
}

// Summary aggregates Finding counts and overall pass/fail state.
type Summary struct {
	Pass int  `json:"pass"`
	Warn int  `json:"warn"`
	Fail int  `json:"fail"`
	OK   bool `json:"ok"`
}

// Report is the structured JSON and terminal-printable result of `osf doctor`.
type Report struct {
	GeneratedAt time.Time `json:"generatedAt"`
	FactoryDir  string    `json:"factoryDir"`
	FactoryName string    `json:"factoryName,omitempty"`
	Scope       Scope     `json:"scope"`
	Findings    []Finding `json:"findings"`
	Summary     Summary   `json:"summary"`
}

// Options configures a `doctor.Run` invocation.
type Options struct {
	FactoryDir       string
	Scope            Scope
	ManifestPath     string
	ProbeProviders   bool
	LocalShim        bool
	Now              func() time.Time
	LookPath         func(string) (string, error)
	LookupEnv        func(string) (string, bool)
	RunProbeCmd      func(ctx context.Context, name string, args ...string) error
	TransportFactory func(runtimeName string, rt spec.Runtime) (bootstrap.Transport, error)
}

// Run executes read-only, value-free diagnostics across the selected doctor scopes.
func Run(ctx context.Context, opts Options) (*Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dir := strings.TrimSpace(opts.FactoryDir)
	if dir == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve factory dir: %w", err)
	}
	scope := opts.Scope
	if scope == "" {
		scope = ScopeAll
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	rep := &Report{
		GeneratedAt: nowFn().UTC(),
		FactoryDir:  absDir,
		Scope:       scope,
		Findings:    make([]Finding, 0),
	}

	// Secret scan always works directly on files so it catches leaks even if schema validation fails.
	if scope == ScopeAll || scope == ScopeSecrets {
		rep.Findings = append(rep.Findings, ScanSecrets(absDir)...)
	}

	needsTree := scope == ScopeAll || scope == ScopeProviders || scope == ScopeArtifacts || scope == ScopeIngress || scope == ScopeRuntimes
	var tree *spec.FactoryTree
	if needsTree {
		loaded, valErr := spec.ValidateDir(absDir)
		if valErr != nil {
			rep.Findings = append(rep.Findings, Finding{
				Scope:       scope,
				Check:       "spec.validate",
				Status:      StatusFail,
				Message:     valErr.Error(),
				Remediation: "Fix the osfs/0.1 configuration error and re-run `osf validate`.",
			})
		} else {
			tree = loaded
			rep.FactoryName = tree.Factory.Name
			rep.Findings = append(rep.Findings, Finding{
				Scope:   scope,
				Check:   "spec.validate",
				Status:  StatusPass,
				File:    "factory.yaml",
				Message: fmt.Sprintf("Valid %s factory %q (%d triggers, %d runtimes, %d automations).", tree.Factory.SchemaVersion, tree.Factory.Name, len(tree.Triggers), len(tree.Runtimes), len(tree.Automations)),
			})
		}
	}

	if tree != nil && (scope == ScopeAll || scope == ScopeProviders) {
		rep.Findings = append(rep.Findings, CheckProviders(ctx, tree, opts)...)
	}
	if tree != nil && (scope == ScopeAll || scope == ScopeArtifacts) {
		rep.Findings = append(rep.Findings, CheckArtifacts(ctx, tree, opts)...)
	} else if opts.LocalShim && scope == ScopeArtifacts {
		rep.Findings = append(rep.Findings, CheckArtifacts(ctx, nil, opts)...)
	}
	if tree != nil && (scope == ScopeAll || scope == ScopeIngress) {
		rep.Findings = append(rep.Findings, CheckIngress(tree, opts.ManifestPath)...)
	}
	if tree != nil && (scope == ScopeRuntimes || (scope == ScopeAll && opts.TransportFactory != nil)) {
		rep.Findings = append(rep.Findings, CheckRuntimes(ctx, tree, opts)...)
	}

	for _, f := range rep.Findings {
		switch f.Status {
		case StatusPass:
			rep.Summary.Pass++
		case StatusWarn:
			rep.Summary.Warn++
		case StatusFail:
			rep.Summary.Fail++
		}
	}
	rep.Summary.OK = rep.Summary.Fail == 0
	return rep, nil
}

// CheckRuntimes queries configured VMs via status checks and emits runtime health findings.
func CheckRuntimes(ctx context.Context, tree *spec.FactoryTree, opts Options) []Finding {
	rep, err := status.Collect(ctx, tree, status.Options{
		CheckRuntimes:    true,
		NoGitHub:         true,
		TransportFactory: opts.TransportFactory,
	})
	if err != nil {
		return []Finding{{
			Scope:       ScopeRuntimes,
			Check:       "runtime.status",
			Status:      StatusFail,
			Message:     fmt.Sprintf("failed to inspect runtimes: %v", err),
			Remediation: "Check SSH/Orb/Lima connectivity and run `osf runtime status <name>`.",
		}}
	}
	out := make([]Finding, 0, len(rep.Runtimes))
	for _, rt := range rep.Runtimes {
		fileRef := "runtimes/" + rt.RuntimeName + ".yaml"
		if rt.Error != "" {
			out = append(out, Finding{
				Scope:       ScopeRuntimes,
				Check:       "runtime.health",
				Status:      StatusFail,
				File:        fileRef,
				Message:     fmt.Sprintf("runtime %q unreachable or unhealthy: %s", rt.RuntimeName, rt.Error),
				Remediation: fmt.Sprintf("Inspect VM reachability and run `osf runtime bootstrap %s`.", rt.RuntimeName),
			})
			continue
		}
		if !rt.PolicyInSync {
			out = append(out, Finding{
				Scope:       ScopeRuntimes,
				Check:       "runtime.policy_sync",
				Status:      StatusFail,
				File:        fileRef,
				Message:     fmt.Sprintf("runtime %q /etc/osf/runner-policy.yaml has drifted from git spec", rt.RuntimeName),
				Remediation: fmt.Sprintf("Run `osf runtime bootstrap %s` to sync runner-policy.yaml.", rt.RuntimeName),
			})
			continue
		}
		if rt.RunnerService != "active" && rt.RunnerService != "" {
			out = append(out, Finding{
				Scope:       ScopeRuntimes,
				Check:       "runtime.runner_service",
				Status:      StatusFail,
				File:        fileRef,
				Message:     fmt.Sprintf("runtime %q runner service state is %q (expected active)", rt.RuntimeName, rt.RunnerService),
				Remediation: fmt.Sprintf("Restart actions/runner service or re-run `osf runtime bootstrap %s`.", rt.RuntimeName),
			})
			continue
		}
		out = append(out, Finding{
			Scope:   ScopeRuntimes,
			Check:   "runtime.health",
			Status:  StatusPass,
			File:    fileRef,
			Message: fmt.Sprintf("runtime %q (%s) policy in sync and runner service %s.", rt.RuntimeName, rt.Target, rt.RunnerService),
		})
	}
	return out
}

// FormatTable renders a concise human-readable doctor summary without printing any secret values.
func FormatTable(w io.Writer, rep *Report) {
	if rep == nil {
		return
	}
	name := rep.FactoryName
	if name == "" {
		name = filepath.Base(rep.FactoryDir)
	}
	fmt.Fprintf(w, "osf doctor (%s)  |  Factory: %s  |  Pass: %d  Warn: %d  Fail: %d\n\n",
		rep.Scope, name, rep.Summary.Pass, rep.Summary.Warn, rep.Summary.Fail)

	for _, f := range rep.Findings {
		loc := f.File
		if loc != "" && f.Line > 0 {
			loc = fmt.Sprintf("%s:%d", loc, f.Line)
		}
		if loc == "" {
			loc = "-"
		}
		fmt.Fprintf(w, "[%-4s] %-22s %-28s %s\n", strings.ToUpper(string(f.Status)), f.Check, loc, f.Message)
		if f.Remediation != "" && f.Status != StatusPass {
			fmt.Fprintf(w, "       fix: %s\n", f.Remediation)
		}
	}
}
