package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/artifacts"
	"github.com/ifokeev/open-software-factory/internal/bootstrap"
	"github.com/ifokeev/open-software-factory/internal/completions"
	"github.com/ifokeev/open-software-factory/internal/dashboard"
	"github.com/ifokeev/open-software-factory/internal/doctor"
	"github.com/ifokeev/open-software-factory/internal/harness"
	"github.com/ifokeev/open-software-factory/internal/mcp"
	"github.com/ifokeev/open-software-factory/internal/scaffold"
	"github.com/ifokeev/open-software-factory/internal/secrets"
	"github.com/ifokeev/open-software-factory/internal/selfupdate"
	"github.com/ifokeev/open-software-factory/internal/spec"
	"github.com/ifokeev/open-software-factory/internal/state"
	"github.com/ifokeev/open-software-factory/internal/status"
)

var version = "dev"

type multiStringFlag []string

func (m *multiStringFlag) String() string { return strings.Join(*m, ",") }
func (m *multiStringFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "osf: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	return runWithWriters(args, os.Stdin, os.Stdout)
}

func runWithWriters(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		printUsageTo(stdout)
		return fmt.Errorf("subcommand required")
	}

	switch args[0] {
	case "init":
		return cmdInit(args[1:], stdout)
	case "upgrade":
		return cmdUpgrade(args[1:], stdout)
	case "validate":
		return cmdValidate(args[1:], stdout)
	case "compile":
		return cmdCompile(args[1:], stdout)
	case "doctor":
		return cmdDoctor(args[1:], stdout)
	case "resolve-dispatch":
		return cmdResolveDispatch(args[1:], stdout)
	case "status":
		return cmdStatus(args[1:], stdout)
	case "harnesses":
		return cmdHarnesses(args[1:], stdout)
	case "runtime":
		return cmdRuntime(args[1:], stdout)
	case "dashboard":
		return cmdDashboard(args[1:], stdout)
	case "mcp":
		return cmdMCP(args[1:], stdin, stdout)
	case "state":
		return cmdState(args[1:], stdout)
	case "update":
		return cmdUpdate(args[1:], stdout)
	case "completions":
		return cmdCompletions(args[1:], stdout)
	case "__complete":
		return cmdComplete(args[1:], stdout)
	case "version", "--version", "-v":
		return cmdVersion(args[1:], stdout)
	case "help", "--help", "-h":
		return cmdHelp(args[1:], stdout)
	default:
		printUsageTo(stdout)
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func printUsageTo(w io.Writer) {
	fmt.Fprint(w, `Open Software Factory CLI (osfs/0.1)

Usage:
  osf init [dir] [--force] [--no-gh-detect] [--tool <list>] [--json]  Scaffold a starter factory repo
  osf upgrade [dir] [--tool <list>] [--workflows] [--dry-run] [--json]  Refresh bundled skills, rules & workflows
  osf validate [dir] [--json]                                          Validate factory.yaml, triggers, runtimes, automations & skills
  osf compile [dir] [--out manifest.json] [--json]                     Compile deterministic routes & UTC crons for Cloudflare
  osf doctor [all|secrets|providers|artifacts|ingress|runtimes] [dir] [flags]    Run read-only, value-free preflight diagnostics
  osf status [dir] [flags]                                                       Show automations, 24h UTC schedule, recent runs & runtime health
  osf harnesses [--json]                                                         List all built-in coding agent harness adapters & aliases
  osf resolve-dispatch [flags]                                                   Validate workflow_dispatch inputs and print execution plan
  osf runtime <bootstrap|status|revoke> <name> [flags]                           Commission, inspect, or revoke an isolated Linux VM runtime
  osf state <list|show|reset> [automation-id] [dir] [--store id] [flags]         Inspect or reset persisted cross-run automation state
  osf dashboard [dir] [--host 127.0.0.1] [--port 8787] [--no-github]   Serve local read-only Web dashboard
  osf mcp [dir]                                                        Run read-only stdio JSON-RPC 2.0 MCP server
  osf update [--check] [--version tag] [--include-runner] [--json]     Self-update osf with checksum verification
  osf completions <bash|zsh|fish>                                      Generate shell completion script
  osf version [--json]                                                 Print CLI and spec version
  osf help [command] [--json]                                          Show help or machine-readable JSON CLI schema
`)
}

// normalizeArgs allows flags to appear after positional arguments (standard CLI UX).
func normalizeArgs(args []string, valuedFlags map[string]bool) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(name, "=") && valuedFlags[name] && i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		pos = append(pos, a)
	}
	return append(flags, pos...)
}

func writeJSON(w io.Writer, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(raw))
	return err
}

func cmdVersion(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "Emit version as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, map[string]string{
			"name":          "osf",
			"version":       version,
			"schemaVersion": spec.SchemaVersion,
		})
	}
	fmt.Fprintf(stdout, "osf %s (%s)\n", version, spec.SchemaVersion)
	return nil
}

func cmdInit(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	force := fs.Bool("force", false, "Overwrite files in a non-empty target directory")
	dirFlag := fs.String("dir", "", "Target directory (optional positional alternative)")
	noGHDetect := fs.Bool("no-gh-detect", false, "Skip auto-detecting github.allowedActorIds via gh CLI")
	asJSON := fs.Bool("json", false, "Emit init result as JSON")
	var tools multiStringFlag
	fs.Var(&tools, "tool", "AI coding tool target(s) to scaffold rules/skills for")
	if err := fs.Parse(normalizeArgs(args, map[string]bool{"dir": true, "tool": true})); err != nil {
		return err
	}
	target := "."
	if *dirFlag != "" {
		target = *dirFlag
	} else if fs.NArg() > 0 {
		target = fs.Arg(0)
	}

	res, err := scaffold.InitWithOptions(context.Background(), target, scaffold.InitOptions{
		Force:      *force,
		SkipDetect: *noGHDetect,
		Tools:      tools,
	})
	if err != nil {
		return err
	}

	abs, _ := filepath.Abs(target)
	if *asJSON {
		return writeJSON(stdout, map[string]any{
			"factoryDir":    abs,
			"created":       res.Created,
			"tools":         res.Tools,
			"detectedActor": res.DetectedActor,
		})
	}

	fmt.Fprintf(stdout, "Initialized factory starter in %s (%d files):\n", abs, len(res.Created))
	for _, f := range res.Created {
		fmt.Fprintf(stdout, "  - %s\n", f)
	}
	if res.DetectedActor != nil {
		if res.DetectedActor.Login != "" {
			fmt.Fprintf(stdout, "Populated github.allowedActorIds with %d (%s) via gh CLI.\n", res.DetectedActor.ID, res.DetectedActor.Login)
		} else {
			fmt.Fprintf(stdout, "Populated github.allowedActorIds with %d via gh CLI.\n", res.DetectedActor.ID)
		}
	} else {
		fmt.Fprintln(stdout, "Note: replace placeholder github.allowedActorIds (12345) in factory.yaml with your numeric GitHub ID (`gh api user --jq .id`).")
	}
	return nil
}

func cmdUpgrade(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	factoryDir := fs.String("factory-dir", "", "Path to existing factory repository root")
	workflows := fs.Bool("workflows", false, "Refresh starter .github/workflows/*.yml files from template")
	force := fs.Bool("force", false, "Overwrite AGENTS.md if it already exists")
	dryRun := fs.Bool("dry-run", false, "Show files that would be created or updated without writing")
	asJSON := fs.Bool("json", false, "Emit upgrade result as JSON")
	var tools multiStringFlag
	fs.Var(&tools, "tool", "Tool target(s) to install or refresh")

	if err := fs.Parse(normalizeArgs(args, map[string]bool{"factory-dir": true, "tool": true})); err != nil {
		return err
	}
	dir := "."
	if *factoryDir != "" {
		dir = *factoryDir
	} else if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}

	res, err := scaffold.Upgrade(dir, scaffold.UpgradeOptions{
		Tools:     tools,
		Workflows: *workflows,
		Force:     *force,
		DryRun:    *dryRun,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, res)
	}
	prefix := "Upgraded"
	if res.DryRun {
		prefix = "[dry-run] Upgrade plan for"
	}
	fmt.Fprintf(stdout, "%s %s: %d created, %d updated, %d unchanged\n",
		prefix, res.FactoryDir, len(res.Created), len(res.Updated), len(res.Unchanged))
	for _, f := range res.Created {
		fmt.Fprintf(stdout, "  + %s\n", f)
	}
	for _, f := range res.Updated {
		fmt.Fprintf(stdout, "  ~ %s\n", f)
	}
	return nil
}

func cmdValidate(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "Emit validation summary as JSON")
	if err := fs.Parse(normalizeArgs(args, nil)); err != nil {
		return err
	}
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	tree, err := spec.ValidateDir(dir)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, map[string]any{
			"valid":           true,
			"schemaVersion":   tree.Factory.SchemaVersion,
			"factoryName":     tree.Factory.Name,
			"secretProviders": len(tree.Factory.SecretProviders),
			"triggers":        len(tree.Triggers),
			"projects":        len(tree.Factory.Projects),
			"runtimes":        len(tree.Runtimes),
			"automations":     len(tree.Automations),
			"skills":          len(tree.Skills),
		})
	}
	fmt.Fprintf(stdout, "Valid %s factory %q: %d secret providers, %d triggers, %d projects, %d runtimes, %d automations, %d global skills\n",
		tree.Factory.SchemaVersion,
		tree.Factory.Name,
		len(tree.Factory.SecretProviders),
		len(tree.Triggers),
		len(tree.Factory.Projects),
		len(tree.Runtimes),
		len(tree.Automations),
		len(tree.Skills),
	)
	return nil
}

func cmdCompile(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("compile", flag.ContinueOnError)
	outPath := fs.String("out", "-", "Output manifest path ('-' writes to stdout)")
	asJSON := fs.Bool("json", false, "Emit compile result summary as JSON when --out is a file")
	if err := fs.Parse(normalizeArgs(args, map[string]bool{"out": true})); err != nil {
		return err
	}
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	tree, err := spec.ValidateDir(dir)
	if err != nil {
		return err
	}
	manifest, err := spec.CompileManifest(tree)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	if *outPath == "-" {
		_, err := stdout.Write(raw)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, raw, 0o644); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, map[string]any{
			"compiled":   true,
			"outPath":    *outPath,
			"routes":     len(manifest.Routes),
			"cronJobs":   len(manifest.CronJobs),
			"specSha256": manifest.SpecSHA256,
		})
	}
	fmt.Fprintf(stdout, "Compiled %d routes and %d cronJobs to %s\n", len(manifest.Routes), len(manifest.CronJobs), *outPath)
	return nil
}

func cmdDoctor(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	factoryDir := fs.String("factory-dir", "", "Path to factory repository root")
	manifestPath := fs.String("manifest", "", "Optional compiled manifest.json path to verify parity against")
	probe := fs.Bool("probe", false, "Execute read-only live auth probes for CLI secret providers and artifact stores")
	localShim := fs.Bool("local-shim", false, "Run loopback SigV4 S3 smoke test for artifact stores (zero cloud credentials)")
	asJSON := fs.Bool("json", false, "Emit doctor report as JSON")

	valued := map[string]bool{"factory-dir": true, "manifest": true}
	if err := fs.Parse(normalizeArgs(args, valued)); err != nil {
		return err
	}

	scope := doctor.ScopeAll
	dir := "."
	if fs.NArg() > 0 {
		first := fs.Arg(0)
		if parsedScope, scopeErr := doctor.ParseScope(first); scopeErr == nil {
			scope = parsedScope
			if fs.NArg() > 1 {
				dir = fs.Arg(1)
			}
		} else {
			dir = first
		}
	}
	if *factoryDir != "" {
		dir = *factoryDir
	}

	rep, err := doctor.Run(context.Background(), doctor.Options{
		FactoryDir:     dir,
		Scope:          scope,
		ManifestPath:   *manifestPath,
		ProbeProviders: *probe,
		LocalShim:      *localShim,
	})
	if err != nil {
		return err
	}

	if *asJSON {
		if err := writeJSON(stdout, rep); err != nil {
			return err
		}
	} else {
		doctor.FormatTable(stdout, rep)
	}
	if !rep.Summary.OK {
		return fmt.Errorf("doctor reported %d failing check(s)", rep.Summary.Fail)
	}
	return nil
}

func cmdResolveDispatch(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("resolve-dispatch", flag.ContinueOnError)
	factoryDir := fs.String("factory-dir", ".", "Path to factory repository root")
	automationID := fs.String("automation", "", "Automation ID (from automations/<id>.md)")
	repo := fs.String("repo", "", "Target repository (owner/name)")
	triggerType := fs.String("trigger-type", "manual", "Trigger type: manual | webhook | cron")
	webhookSource := fs.String("webhook-source", "", "Webhook trigger name when trigger-type=webhook")
	event := fs.String("event", "", "Webhook event name when trigger-type=webhook")
	label := fs.String("label", "", "Optional label name when trigger-type=webhook (github provider)")
	externalID := fs.String("external-id", "", "Optional bounded external reference ID when trigger-type=webhook")
	actorID := fs.Int64("actor-id", 0, "Numeric GitHub actor ID")
	itemNumber := fs.Int("item-number", 0, "Optional GitHub issue or PR number")
	runtimeOverride := fs.String("runtime", "", "Optional runtime override")
	githubOutput := fs.String("github-output", "", "Optional $GITHUB_OUTPUT file path to append workflow outputs")

	valued := map[string]bool{
		"factory-dir": true, "automation": true, "repo": true,
		"trigger-type": true, "webhook-source": true, "event": true, "label": true,
		"external-id": true, "actor-id": true, "item-number": true, "runtime": true,
		"github-output": true,
	}
	if err := fs.Parse(normalizeArgs(args, valued)); err != nil {
		return err
	}

	tree, err := spec.ValidateDir(*factoryDir)
	if err != nil {
		return err
	}

	plan, err := spec.ResolveDispatch(tree, spec.DispatchRequest{
		AutomationID:    *automationID,
		Repo:            *repo,
		TriggerType:     *triggerType,
		WebhookSource:   *webhookSource,
		Event:           *event,
		Label:           *label,
		ExternalID:      *externalID,
		ActorID:         *actorID,
		ItemNumber:      *itemNumber,
		RuntimeOverride: *runtimeOverride,
	})
	if err != nil {
		return err
	}

	if *githubOutput != "" {
		f, err := os.OpenFile(*githubOutput, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return fmt.Errorf("open github-output %s: %w", *githubOutput, err)
		}
		defer f.Close()
		lines := []string{
			fmt.Sprintf("automation_id=%s", plan.AutomationID),
			fmt.Sprintf("project=%s", plan.Project),
			fmt.Sprintf("repo=%s", plan.Repo),
			fmt.Sprintf("runtime=%s", plan.Runtime),
			fmt.Sprintf("runner_labels=%s", plan.RunnerLabelsJSON),
			fmt.Sprintf("harness=%s", plan.Harness),
			fmt.Sprintf("concurrency_group=%s", plan.ConcurrencyGroup),
			fmt.Sprintf("cancel_in_progress=%t", plan.CancelInProgress),
			fmt.Sprintf("approval_env=%s", plan.ApprovalEnv),
			fmt.Sprintf("effective_actor_id=%d", plan.EffectiveActorID),
			fmt.Sprintf("timeout=%s", plan.Timeout),
		}
		if _, err := f.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
			return fmt.Errorf("write github-output: %w", err)
		}
	}

	return writeJSON(stdout, plan)
}

func cmdStatus(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	factoryDir := fs.String("factory-dir", "", "Path to factory repository root (defaults to positional dir or '.')")
	controlRepo := fs.String("control-repo", "", "Control GitHub repository (owner/name, auto-detected from git origin when omitted)")
	windowStr := fs.String("window", "24h", "Upcoming UTC cron schedule lookahead window (e.g. 24h, 48h)")
	limit := fs.Int("limit", 15, "Maximum recent GitHub Actions runs to fetch")
	checkRuntimes := fs.Bool("check-runtimes", false, "Query registered VMs via osf runtime status checks")
	githubAPIURL := fs.String("github-api-url", "https://api.github.com", "GitHub REST API base URL")
	noGitHub := fs.Bool("no-github", false, "Skip GitHub Actions API query (local spec + UTC schedule only)")
	asJSON := fs.Bool("json", false, "Print status report as JSON")

	valued := map[string]bool{
		"factory-dir": true, "control-repo": true, "window": true,
		"limit": true, "github-api-url": true,
	}
	if err := fs.Parse(normalizeArgs(args, valued)); err != nil {
		return err
	}

	dir := "."
	if *factoryDir != "" {
		dir = *factoryDir
	} else if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}

	window, err := time.ParseDuration(*windowStr)
	if err != nil {
		return fmt.Errorf("invalid --window %q: %w", *windowStr, err)
	}

	tree, err := spec.ValidateDir(dir)
	if err != nil {
		return err
	}

	rep, err := status.Collect(context.Background(), tree, status.Options{
		ControlRepo:      *controlRepo,
		Window:           window,
		Limit:            *limit,
		CheckRuntimes:    *checkRuntimes,
		GitHubAPIBaseURL: *githubAPIURL,
		NoGitHub:         *noGitHub,
	})
	if err != nil {
		return err
	}

	if *asJSON {
		return writeJSON(stdout, rep)
	}
	status.FormatTable(stdout, rep, time.Now().UTC())
	return nil
}

func cmdRuntime(args []string, stdout io.Writer) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: osf runtime <bootstrap|status|revoke> <runtime-name> [flags]")
	}
	sub := args[0]
	rest := args[1:]
	var runtimeName string
	var flagArgs []string
	for _, a := range rest {
		if runtimeName == "" && !strings.HasPrefix(a, "-") {
			runtimeName = a
			continue
		}
		flagArgs = append(flagArgs, a)
	}
	if runtimeName == "" {
		return fmt.Errorf("runtime name is required")
	}

	switch sub {
	case "bootstrap":
		return cmdRuntimeBootstrap(runtimeName, flagArgs, stdout)
	case "status":
		return cmdRuntimeStatus(runtimeName, flagArgs, stdout)
	case "revoke":
		return cmdRuntimeRevoke(runtimeName, flagArgs, stdout)
	default:
		return fmt.Errorf("unknown runtime subcommand %q (expected bootstrap, status, revoke)", sub)
	}
}

func cmdRuntimeBootstrap(runtimeName string, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("runtime bootstrap", flag.ContinueOnError)
	factoryDir := fs.String("factory-dir", ".", "Path to factory repository root")
	controlRepo := fs.String("control-repo", "", "Control GitHub repository (owner/name)")
	hostOverride := fs.String("host", "", "Explicit SSH host or IP override")
	tfDir := fs.String("tf-dir", "", "Terraform/OpenTofu directory for reading ssh_host output")
	workdirRoot := fs.String("workdir-root", "/var/lib/osf/work", "Host workdir root enforced by runner-policy.yaml")
	opTokenEnv := fs.String("op-token-env", "", "Host env var containing per-runtime OP_SERVICE_ACCOUNT_TOKEN to stream")
	runnerTokenEnv := fs.String("runner-token-env", "", "Host env var containing one-time GitHub runner registration token")
	skipCodex := fs.Bool("skip-codex-login", false, "Alias for --skip-harness-auth")
	skipAuth := fs.Bool("skip-harness-auth", false, "Skip non-interactive harness auth checks under osf-agent")
	reauth := fs.Bool("reauth", false, "Re-run harness auth login (where supported) under osf-agent")
	dryRun := fs.Bool("dry-run", false, "Print bootstrap plan without modifying the target VM")
	asJSON := fs.Bool("json", false, "Emit bootstrap result as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	tree, err := spec.ValidateDir(*factoryDir)
	if err != nil {
		return err
	}
	rt, ok := tree.Runtimes[runtimeName]
	if !ok {
		return fmt.Errorf("runtime %q not found under %s/runtimes/", runtimeName, *factoryDir)
	}

	target, kind := bootstrap.ResolveTarget(runtimeName, rt, *hostOverride, *tfDir, nil, bootstrap.TofuOutputHost)
	sshUser := "osf-admin"
	if rt.SSH != nil && rt.SSH.User != "" {
		sshUser = rt.SSH.User
	}
	tr, err := bootstrap.NewTransport(kind, target, sshUser)
	if err != nil {
		return err
	}

	var opToken, regToken string
	if *opTokenEnv != "" {
		opToken = os.Getenv(*opTokenEnv)
	}
	if *runnerTokenEnv != "" {
		regToken = os.Getenv(*runnerTokenEnv)
	}

	res, err := bootstrap.Bootstrap(context.Background(), tree, tr, bootstrap.BootstrapOptions{
		FactoryDir:              *factoryDir,
		RuntimeName:             runtimeName,
		ControlRepo:             *controlRepo,
		WorkdirRoot:             *workdirRoot,
		HostOverride:            *hostOverride,
		TofuDir:                 *tfDir,
		OnePasswordServiceToken: opToken,
		RunnerRegToken:          regToken,
		SkipCodexLogin:          *skipCodex,
		SkipHarnessAuth:         *skipAuth,
		Reauth:                  *reauth,
		DryRun:                  *dryRun,
	})
	if err != nil {
		return err
	}

	if *asJSON {
		return writeJSON(stdout, res)
	}

	mode := "Bootstrapped"
	if *dryRun {
		mode = "[dry-run] Bootstrap plan for"
	}
	fmt.Fprintf(stdout, "%s runtime %q via %s (%s)\n", mode, runtimeName, res.Transport, res.Target)
	fmt.Fprintf(stdout, "  Policy SHA-256: %s\n", res.PolicySHA256)
	for i, step := range res.Steps {
		fmt.Fprintf(stdout, "  %d. %s\n", i+1, step)
	}
	for _, chk := range res.ChecksPassed {
		fmt.Fprintf(stdout, "  [PASS] %s\n", chk)
	}
	return nil
}

func cmdRuntimeStatus(runtimeName string, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("runtime status", flag.ContinueOnError)
	factoryDir := fs.String("factory-dir", ".", "Path to factory repository root")
	hostOverride := fs.String("host", "", "Explicit SSH host or IP override")
	tfDir := fs.String("tf-dir", "", "Terraform/OpenTofu directory for reading ssh_host output")
	asJSON := fs.Bool("json", false, "Emit runtime status as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	tree, err := spec.ValidateDir(*factoryDir)
	if err != nil {
		return err
	}
	rt, ok := tree.Runtimes[runtimeName]
	if !ok {
		return fmt.Errorf("unknown runtime %q", runtimeName)
	}
	target, kind := bootstrap.ResolveTarget(runtimeName, rt, *hostOverride, *tfDir, nil, bootstrap.TofuOutputHost)
	tr, err := bootstrap.NewTransport(kind, target, "osf-admin")
	if err != nil {
		return err
	}
	rep, err := bootstrap.Status(context.Background(), tree, tr, runtimeName)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, rep)
	}
	authDisplay := rep.CodexAuth
	if len(rep.HarnessAuth) > 0 {
		parts := make([]string, 0, len(rep.HarnessAuth))
		for _, k := range spec.SortedKeys(rep.HarnessAuth) {
			parts = append(parts, k+"="+rep.HarnessAuth[k])
		}
		authDisplay = strings.Join(parts, ", ")
	}
	fmt.Fprintf(stdout, "Runtime %s (%s):\n  Policy in sync: %v (expected=%s remote=%s)\n  Runner service: %s\n  Harness auth:   %s\n",
		rep.RuntimeName, rep.Target, rep.PolicyInSync, rep.ExpectedSHA, rep.RemoteSHA, rep.RunnerService, authDisplay)
	return nil
}

func cmdRuntimeRevoke(runtimeName string, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("runtime revoke", flag.ContinueOnError)
	factoryDir := fs.String("factory-dir", ".", "Path to factory repository root")
	hostOverride := fs.String("host", "", "Explicit SSH host or IP override")
	tfDir := fs.String("tf-dir", "", "Terraform/OpenTofu directory for reading ssh_host output")
	dryRun := fs.Bool("dry-run", false, "Print revoke plan without mutating VM")
	asJSON := fs.Bool("json", false, "Emit revoke plan as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	tree, err := spec.ValidateDir(*factoryDir)
	if err != nil {
		return err
	}
	rt, ok := tree.Runtimes[runtimeName]
	if !ok {
		return fmt.Errorf("unknown runtime %q", runtimeName)
	}
	target, kind := bootstrap.ResolveTarget(runtimeName, rt, *hostOverride, *tfDir, nil, bootstrap.TofuOutputHost)
	tr, err := bootstrap.NewTransport(kind, target, "osf-admin")
	if err != nil {
		return err
	}
	steps, err := bootstrap.Revoke(context.Background(), tr, runtimeName, *dryRun)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, map[string]any{
			"runtime": runtimeName,
			"dryRun":  *dryRun,
			"steps":   steps,
		})
	}
	for i, s := range steps {
		fmt.Fprintf(stdout, "  %d. %s\n", i+1, s)
	}
	return nil
}

func cmdHarnesses(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("harnesses", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "Emit harness catalog as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	catalog := harness.Catalog()
	if *asJSON {
		return writeJSON(stdout, catalog)
	}
	fmt.Fprintf(stdout, "%-14s %-10s %-26s %s\n", "ADAPTER", "BINARY", "ALIASES", "DESCRIPTION")
	for _, info := range catalog {
		bin := info.DefaultCommand
		if bin == "" {
			bin = "<command>"
		}
		aliases := "-"
		if len(info.Aliases) > 0 {
			aliases = strings.Join(info.Aliases, ", ")
		}
		fmt.Fprintf(stdout, "%-14s %-10s %-26s %s\n", info.Name, bin, aliases, info.Description)
	}
	return nil
}

func cmdDashboard(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("dashboard", flag.ContinueOnError)
	factoryDir := fs.String("factory-dir", "", "Path to factory repository root")
	controlRepo := fs.String("control-repo", "", "Control GitHub repository (owner/name)")
	host := fs.String("host", "127.0.0.1", "Bind host (loopback enforced unless --allow-remote)")
	port := fs.Int("port", 8787, "TCP port to listen on")
	allowRemote := fs.Bool("allow-remote", false, "Allow binding non-loopback host")
	noGitHub := fs.Bool("no-github", false, "Skip GitHub Actions API queries")

	valued := map[string]bool{"factory-dir": true, "control-repo": true, "host": true, "port": true}
	if err := fs.Parse(normalizeArgs(args, valued)); err != nil {
		return err
	}
	dir := "."
	if *factoryDir != "" {
		dir = *factoryDir
	} else if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	return dashboard.Serve(ctx, dashboard.Options{
		FactoryDir:  dir,
		ControlRepo: *controlRepo,
		Host:        *host,
		Port:        *port,
		AllowRemote: *allowRemote,
		NoGitHub:    *noGitHub,
		Ready: func(url string) {
			fmt.Fprintf(stdout, "Open Software Factory local dashboard (read-only): %s\nPress Ctrl+C to stop.\n", url)
		},
	})
}

func cmdMCP(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	if err := fs.Parse(normalizeArgs(args, nil)); err != nil {
		return err
	}
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	return mcp.Serve(context.Background(), stdin, stdout, mcp.Options{
		FactoryDir: dir,
		Version:    version,
	})
}

func cmdUpdate(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	checkOnly := fs.Bool("check", false, "Check latest release without replacing binaries")
	targetVersion := fs.String("version", "latest", "Release version tag to install")
	repo := fs.String("repo", selfupdate.DefaultRepo, "GitHub release repository")
	includeRunner := fs.Bool("include-runner", false, "Also update sibling osf-run if present next to osf")
	asJSON := fs.Bool("json", false, "Emit update status as JSON")

	valued := map[string]bool{"version": true, "repo": true}
	if err := fs.Parse(normalizeArgs(args, valued)); err != nil {
		return err
	}

	res, err := selfupdate.Run(selfupdate.Options{
		CurrentVersion: version,
		TargetVersion:  *targetVersion,
		Repo:           *repo,
		IncludeRunner:  *includeRunner,
		CheckOnly:      *checkOnly,
		Token:          os.Getenv("GH_TOKEN"),
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, res)
	}
	if res.UpToDate {
		fmt.Fprintf(stdout, "osf is already up to date (%s).\n", res.CurrentVersion)
		return nil
	}
	if res.CheckOnly {
		fmt.Fprintf(stdout, "Update available: current=%s latest=%s (%s/%s)\n",
			res.CurrentVersion, res.LatestVersion, res.OS, res.Arch)
		return nil
	}
	fmt.Fprintf(stdout, "Updated osf to %s:\n", res.LatestVersion)
	for _, p := range res.Updated {
		fmt.Fprintf(stdout, "  - %s\n", p)
	}
	return nil
}

func cmdCompletions(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: osf completions <bash|zsh|fish>")
	}
	script, err := completions.Generate(args[0])
	if err != nil {
		return err
	}
	_, err = io.WriteString(stdout, script)
	return err
}

func cmdComplete(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return nil
	}
	dir := "."
	if len(args) > 1 && args[1] != "" {
		dir = args[1]
	}
	for _, c := range completions.DynamicCandidates(args[0], dir) {
		fmt.Fprintln(stdout, c)
	}
	return nil
}

func cmdState(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: osf state <list|show|reset> [automation-id] [dir] [flags]")
	}
	sub := args[0]
	rest := args[1:]

	fs := flag.NewFlagSet("state "+sub, flag.ContinueOnError)
	factoryDir := fs.String("factory-dir", "", "Path to factory repository root")
	projectFlag := fs.String("project", "", "Project ID (auto-detected from automation frontmatter when omitted)")
	branchFlag := fs.String("branch", "", "State branch name (defaults to automation state.branch or 'osf-state')")
	stateDir := fs.String("state-dir", "", "Optional local state directory overriding orphan Git branch")
	storeFlag := fs.String("store", "", "Artifact store ID from artifacts/<id>.yaml (defaults to automation state.artifacts when set)")
	asJSON := fs.Bool("json", false, "Emit state output as JSON")

	valued := map[string]bool{
		"factory-dir": true, "project": true, "branch": true, "state-dir": true, "store": true,
	}
	if err := fs.Parse(normalizeArgs(rest, valued)); err != nil {
		return err
	}

	ctx := context.Background()
	resolveStore := func(dir, branch, storeID string, tree *spec.FactoryTree) (state.Store, error) {
		if strings.TrimSpace(*stateDir) != "" {
			return &state.FileStore{BaseDir: *stateDir}, nil
		}
		if id := strings.TrimSpace(storeID); id != "" {
			if tree == nil {
				loaded, err := spec.ValidateDir(dir)
				if err != nil {
					return nil, err
				}
				tree = loaded
			}
			storeSpec, ok := tree.ArtifactStores[id]
			if !ok {
				return nil, fmt.Errorf("artifact store %q not found under %s/artifacts/", id, dir)
			}
			resStore, err := artifacts.ResolveStore(ctx, artifacts.ResolveOptions{
				Factory:         tree.Factory,
				StoreID:         id,
				StoreSpec:       storeSpec,
				SecretsRegistry: secrets.NewDefaultRegistry(nil),
			})
			if err != nil {
				return nil, err
			}
			return resStore.Store, nil
		}
		if strings.TrimSpace(branch) == "" {
			branch = state.DefaultBranch
		}
		return &state.OrphanBranchStore{RepoDir: dir, Branch: branch}, nil
	}

	switch sub {
	case "list":
		dir := "."
		if *factoryDir != "" {
			dir = *factoryDir
		} else if fs.NArg() > 0 {
			dir = fs.Arg(0)
		}
		store, err := resolveStore(dir, *branchFlag, *storeFlag, nil)
		if err != nil {
			return err
		}
		items, err := store.List(ctx)
		if err != nil {
			return err
		}
		if *asJSON {
			if items == nil {
				items = []state.StateSummary{}
			}
			return writeJSON(stdout, items)
		}
		if len(items) == 0 {
			fmt.Fprintln(stdout, "No persisted cross-run automation state entries found.")
			return nil
		}
		fmt.Fprintf(stdout, "%-24s %-16s %-6s %-9s %s\n", "AUTOMATION", "PROJECT", "RUNS", "ARTIFACTS", "UPDATED")
		for _, it := range items {
			fmt.Fprintf(stdout, "%-24s %-16s %-6d %-9d %s\n",
				it.AutomationID, it.Project, it.RunCount, it.ArtifactCount, it.UpdatedAt.UTC().Format(time.RFC3339))
		}
		return nil

	case "show", "reset":
		if fs.NArg() < 1 {
			return fmt.Errorf("usage: osf state %s <automation-id> [dir] [--project <id>] [--branch <name>] [--state-dir <path>] [--store <id>] [--json]", sub)
		}
		autoID := fs.Arg(0)
		dir := "."
		if *factoryDir != "" {
			dir = *factoryDir
		} else if fs.NArg() > 1 {
			dir = fs.Arg(1)
		}

		project := *projectFlag
		branch := *branchFlag
		storeID := *storeFlag
		var loadedTree *spec.FactoryTree
		if tree, err := spec.LoadFactoryTree(dir); err == nil {
			loadedTree = tree
			if auto, ok := tree.Automations[autoID]; ok {
				if project == "" {
					project = auto.Project
				}
				if branch == "" && auto.State != nil {
					branch = auto.State.EffectiveBranch()
				}
				if storeID == "" && auto.State != nil {
					storeID = auto.State.Artifacts
				}
			}
		}
		if project == "" {
			return fmt.Errorf("--project is required when automation %q cannot be resolved from %s", autoID, dir)
		}
		store, err := resolveStore(dir, branch, storeID, loadedTree)
		if err != nil {
			return err
		}

		if sub == "reset" {
			if err := store.Reset(ctx, autoID, project); err != nil {
				return err
			}
			if *asJSON {
				return writeJSON(stdout, map[string]any{
					"reset":        true,
					"automationId": autoID,
					"project":      project,
				})
			}
			fmt.Fprintf(stdout, "Reset cross-run state for %s/%s.\n", autoID, project)
			return nil
		}

		st, err := store.Load(ctx, autoID, project)
		if err != nil {
			return err
		}
		if st == nil {
			if *asJSON {
				return writeJSON(stdout, map[string]any{
					"found":        false,
					"automationId": autoID,
					"project":      project,
				})
			}
			fmt.Fprintf(stdout, "No persisted state found for %s/%s.\n", autoID, project)
			return nil
		}
		if *asJSON {
			return writeJSON(stdout, st)
		}
		fmt.Fprintf(stdout, "Automation: %s (%s)\nRun Count:  %d\nUpdated:    %s\nArtifacts:  %d\n",
			st.AutomationID, st.Project, st.RunCount, st.UpdatedAt.UTC().Format(time.RFC3339), len(st.Artifacts))
		if len(st.Cursor) > 0 {
			rawCur, _ := json.Marshal(st.Cursor)
			fmt.Fprintf(stdout, "Cursor:     %s\n", string(rawCur))
		}
		for _, a := range st.Artifacts {
			fmt.Fprintf(stdout, "  - [%s] %s (%d bytes)\n", a.Scope, a.Path, a.SizeBytes)
		}
		return nil

	default:
		return fmt.Errorf("unknown state subcommand %q (expected list, show, reset)", sub)
	}
}
