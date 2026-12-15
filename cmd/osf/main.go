package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"time"

	"github.com/ifokeev/open-software-factory/internal/bootstrap"
	"github.com/ifokeev/open-software-factory/internal/harness"
	"github.com/ifokeev/open-software-factory/internal/scaffold"
	"github.com/ifokeev/open-software-factory/internal/spec"
	"github.com/ifokeev/open-software-factory/internal/status"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "osf: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return fmt.Errorf("subcommand required")
	}

	switch args[0] {
	case "init":
		return cmdInit(args[1:])
	case "validate":
		return cmdValidate(args[1:])
	case "compile":
		return cmdCompile(args[1:])
	case "resolve-dispatch":
		return cmdResolveDispatch(args[1:])
	case "status":
		return cmdStatus(args[1:])
	case "harnesses":
		return cmdHarnesses(args[1:])
	case "runtime":
		return cmdRuntime(args[1:])
	case "version", "--version", "-v":
		fmt.Printf("osf %s (%s)\n", version, spec.SchemaVersion)
		return nil
	case "help", "--help", "-h":
		printUsage()
		return nil
	default:
		printUsage()
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func printUsage() {
	fmt.Print(`Open Software Factory CLI (osfs/0.1)

Usage:
  osf init [dir] [--force] [--no-gh-detect]  Scaffold a new starter factory repository
  osf validate [dir]                       Validate factory.yaml, secrets, triggers, runtimes, automations, and skills
  osf compile [dir] [--out manifest.json]  Compile deterministic routes & UTC crons for Cloudflare
  osf status [dir] [flags]                 Show automations, 24h UTC schedule, recent runs, and optional runtime health
  osf harnesses [--json]                   List all built-in coding agent harness adapters & aliases
  osf resolve-dispatch [flags]             Validate workflow_dispatch inputs and output execution plan
  osf runtime bootstrap <name> [flags]     Commission an isolated Linux VM runtime over SSH/Orb/Lima
  osf runtime status <name> [flags]        Check runtime policy SHA-256 drift and runner health
  osf runtime revoke <name> [flags]        Deregister runner and wipe /etc/osf credentials on a VM
  osf version                              Print CLI and spec version
`)
}

// normalizeArgs allows flags to appear after a positional directory argument (standard CLI UX).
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

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	force := fs.Bool("force", false, "Overwrite files in a non-empty target directory")
	dirFlag := fs.String("dir", "", "Target directory (optional positional alternative)")
	noGHDetect := fs.Bool("no-gh-detect", false, "Skip auto-detecting github.allowedActorIds via gh CLI")
	if err := fs.Parse(normalizeArgs(args, map[string]bool{"dir": true})); err != nil {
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
	})
	if err != nil {
		return err
	}
	abs, _ := filepath.Abs(target)
	fmt.Printf("Initialized factory starter in %s (%d files):\n", abs, len(res.Created))
	for _, f := range res.Created {
		fmt.Printf("  - %s\n", f)
	}
	if res.DetectedActor != nil {
		if res.DetectedActor.Login != "" {
			fmt.Printf("Populated github.allowedActorIds with %d (%s) via gh CLI.\n", res.DetectedActor.ID, res.DetectedActor.Login)
		} else {
			fmt.Printf("Populated github.allowedActorIds with %d via gh CLI.\n", res.DetectedActor.ID)
		}
	} else {
		fmt.Println("Note: replace placeholder github.allowedActorIds (12345) in factory.yaml with your numeric GitHub ID (`gh api user --jq .id`).")
	}
	return nil
}

func cmdValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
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
	fmt.Printf("Valid %s factory %q: %d secret providers, %d triggers, %d projects, %d runtimes, %d automations, %d global skills\n",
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

func cmdCompile(args []string) error {
	fs := flag.NewFlagSet("compile", flag.ContinueOnError)
	outPath := fs.String("out", "-", "Output manifest path ('-' writes to stdout)")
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
		_, err := os.Stdout.Write(raw)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, raw, 0o644); err != nil {
		return err
	}
	fmt.Printf("Compiled %d routes and %d cronJobs to %s\n", len(manifest.Routes), len(manifest.CronJobs), *outPath)
	return nil
}

func cmdResolveDispatch(args []string) error {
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

	out, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}

func cmdStatus(args []string) error {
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
		raw, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(raw))
		return nil
	}
	status.FormatTable(os.Stdout, rep, time.Now().UTC())
	return nil
}

func cmdRuntime(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: osf runtime <bootstrap|status|revoke> <runtime-name> [flags]")
	}
	sub := args[0]
	// Support `<subcommand> <name> [flags]` cleanly with Go's flag package by ensuring name comes first or via flags.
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
		return cmdRuntimeBootstrap(runtimeName, flagArgs)
	case "status":
		return cmdRuntimeStatus(runtimeName, flagArgs)
	case "revoke":
		return cmdRuntimeRevoke(runtimeName, flagArgs)
	default:
		return fmt.Errorf("unknown runtime subcommand %q (expected bootstrap, status, revoke)", sub)
	}
}

func cmdRuntimeBootstrap(runtimeName string, args []string) error {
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

	mode := "Bootstrapped"
	if *dryRun {
		mode = "[dry-run] Bootstrap plan for"
	}
	fmt.Printf("%s runtime %q via %s (%s)\n", mode, runtimeName, res.Transport, res.Target)
	fmt.Printf("  Policy SHA-256: %s\n", res.PolicySHA256)
	for i, step := range res.Steps {
		fmt.Printf("  %d. %s\n", i+1, step)
	}
	for _, chk := range res.ChecksPassed {
		fmt.Printf("  [PASS] %s\n", chk)
	}
	return nil
}

func cmdRuntimeStatus(runtimeName string, args []string) error {
	fs := flag.NewFlagSet("runtime status", flag.ContinueOnError)
	factoryDir := fs.String("factory-dir", ".", "Path to factory repository root")
	hostOverride := fs.String("host", "", "Explicit SSH host or IP override")
	tfDir := fs.String("tf-dir", "", "Terraform/OpenTofu directory for reading ssh_host output")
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
	authDisplay := rep.CodexAuth
	if len(rep.HarnessAuth) > 0 {
		parts := make([]string, 0, len(rep.HarnessAuth))
		for _, k := range spec.SortedKeys(rep.HarnessAuth) {
			parts = append(parts, k+"="+rep.HarnessAuth[k])
		}
		authDisplay = strings.Join(parts, ", ")
	}
	fmt.Printf("Runtime %s (%s):\n  Policy in sync: %v (expected=%s remote=%s)\n  Runner service: %s\n  Harness auth:   %s\n",
		rep.RuntimeName, rep.Target, rep.PolicyInSync, rep.ExpectedSHA, rep.RemoteSHA, rep.RunnerService, authDisplay)
	return nil
}

func cmdHarnesses(args []string) error {
	fs := flag.NewFlagSet("harnesses", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "Emit harness catalog as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	catalog := harness.Catalog()
	if *asJSON {
		raw, err := json.MarshalIndent(catalog, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(raw))
		return nil
	}
	fmt.Printf("%-14s %-10s %-26s %s\n", "ADAPTER", "BINARY", "ALIASES", "DESCRIPTION")
	for _, info := range catalog {
		bin := info.DefaultCommand
		if bin == "" {
			bin = "<command>"
		}
		aliases := "-"
		if len(info.Aliases) > 0 {
			aliases = strings.Join(info.Aliases, ", ")
		}
		fmt.Printf("%-14s %-10s %-26s %s\n", info.Name, bin, aliases, info.Description)
	}
	return nil
}

func cmdRuntimeRevoke(runtimeName string, args []string) error {
	fs := flag.NewFlagSet("runtime revoke", flag.ContinueOnError)
	factoryDir := fs.String("factory-dir", ".", "Path to factory repository root")
	hostOverride := fs.String("host", "", "Explicit SSH host or IP override")
	tfDir := fs.String("tf-dir", "", "Terraform/OpenTofu directory for reading ssh_host output")
	dryRun := fs.Bool("dry-run", false, "Print revoke plan without mutating VM")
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
	for i, s := range steps {
		fmt.Printf("  %d. %s\n", i+1, s)
	}
	return nil
}
