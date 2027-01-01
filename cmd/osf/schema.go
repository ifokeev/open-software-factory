package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/ifokeev/open-software-factory/internal/spec"
)

// CommandSchema describes an `osf` command for both human help and `--json` agent discovery.
type CommandSchema struct {
	Name        string          `json:"name"`
	Usage       string          `json:"usage"`
	Description string          `json:"description"`
	Args        []ArgSchema     `json:"args,omitempty"`
	Flags       []FlagSchema    `json:"flags,omitempty"`
	Subcommands []CommandSchema `json:"subcommands,omitempty"`
}

// ArgSchema describes a positional argument.
type ArgSchema struct {
	Name        string `json:"name"`
	Required    bool   `json:"required"`
	Default     string `json:"default,omitempty"`
	Description string `json:"description"`
}

// FlagSchema describes a CLI flag.
type FlagSchema struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Default     string `json:"default,omitempty"`
	Description string `json:"description"`
}

// CLISchemaCatalog is the top-level JSON schema payload returned by `osf help --json`.
type CLISchemaCatalog struct {
	Name          string          `json:"name"`
	Version       string          `json:"version"`
	SchemaVersion string          `json:"schemaVersion"`
	Commands      []CommandSchema `json:"commands"`
}

func cliCatalog() CLISchemaCatalog {
	return CLISchemaCatalog{
		Name:          "osf",
		Version:       version,
		SchemaVersion: spec.SchemaVersion,
		Commands: []CommandSchema{
			{
				Name:        "init",
				Usage:       "osf init [dir] [--force] [--no-gh-detect] [--tool <list>] [--json]",
				Description: "Scaffold a new starter factory repository with osfs/0.1 configs and coding agent skills.",
				Args:        []ArgSchema{{Name: "dir", Default: ".", Description: "Target directory"}},
				Flags: []FlagSchema{
					{Name: "dir", Type: "string", Description: "Named alternative to positional dir"},
					{Name: "force", Type: "bool", Default: "false", Description: "Overwrite files in a non-empty directory"},
					{Name: "no-gh-detect", Type: "bool", Default: "false", Description: "Skip auto-detecting github.allowedActorIds via gh CLI"},
					{Name: "tool", Type: "string", Description: "Comma-separated or repeated tool target(s): agents, codex, claude, cursor, antigravity, opencode, copilot, amp, windsurf, kiro, all, none"},
					{Name: "json", Type: "bool", Default: "false", Description: "Emit structured JSON output"},
				},
			},
			{
				Name:        "upgrade",
				Usage:       "osf upgrade [dir] [--tool <list>] [--workflows] [--force] [--dry-run] [--json]",
				Description: "Refresh bundled operator skills, tool rules, and optional GitHub workflows without overwriting factory configs.",
				Args:        []ArgSchema{{Name: "dir", Default: ".", Description: "Existing factory repository root"}},
				Flags: []FlagSchema{
					{Name: "factory-dir", Type: "string", Description: "Named alternative to positional dir"},
					{Name: "tool", Type: "string", Description: "Tool target(s) to install or refresh"},
					{Name: "workflows", Type: "bool", Default: "false", Description: "Also refresh starter .github/workflows/*.yml files"},
					{Name: "force", Type: "bool", Default: "false", Description: "Overwrite AGENTS.md if it already exists"},
					{Name: "dry-run", Type: "bool", Default: "false", Description: "Report changes without writing files"},
					{Name: "json", Type: "bool", Default: "false", Description: "Emit structured JSON output"},
				},
			},
			{
				Name:        "validate",
				Usage:       "osf validate [dir] [--json]",
				Description: "Validate factory.yaml, secrets, triggers, runtimes, automations, and global skills against osfs/0.1 schemas.",
				Args:        []ArgSchema{{Name: "dir", Default: ".", Description: "Factory repository root"}},
				Flags:       []FlagSchema{{Name: "json", Type: "bool", Default: "false", Description: "Emit structured JSON output"}},
			},
			{
				Name:        "compile",
				Usage:       "osf compile [dir] [--out manifest.json] [--json]",
				Description: "Compile deterministic routes and UTC cron schedules into a secret-free Cloudflare manifest.",
				Args:        []ArgSchema{{Name: "dir", Default: ".", Description: "Factory repository root"}},
				Flags: []FlagSchema{
					{Name: "out", Type: "string", Default: "-", Description: "Output path ('-' writes manifest JSON to stdout)"},
					{Name: "json", Type: "bool", Default: "false", Description: "Emit structured JSON summary (when writing to a file)"},
				},
			},
			{
				Name:        "doctor",
				Usage:       "osf doctor [all|secrets|providers|artifacts|ingress|runtimes] [dir] [--manifest path] [--probe] [--local-shim] [--json]",
				Description: "Run read-only, value-free preflight checks across plaintext secrets, provider tools, artifact stores, manifest parity, and runtimes.",
				Args: []ArgSchema{
					{Name: "scope", Default: "all", Description: "Diagnostic scope: all, secrets, providers, artifacts, ingress, or runtimes"},
					{Name: "dir", Default: ".", Description: "Factory repository root"},
				},
				Flags: []FlagSchema{
					{Name: "factory-dir", Type: "string", Description: "Named factory directory override"},
					{Name: "manifest", Type: "string", Description: "Compiled manifest.json path to verify parity against"},
					{Name: "probe", Type: "bool", Default: "false", Description: "Execute read-only live auth probes for external secret vaults and artifact stores"},
					{Name: "local-shim", Type: "bool", Default: "false", Description: "Run loopback SigV4 S3 smoke test for artifact stores with zero cloud credentials"},
					{Name: "json", Type: "bool", Default: "false", Description: "Emit structured JSON output"},
				},
			},
			{
				Name:        "status",
				Usage:       "osf status [dir] [flags]",
				Description: "Inspect automations, upcoming UTC cron schedules, recent GitHub Actions runs, and optional runtime VM health.",
				Args:        []ArgSchema{{Name: "dir", Default: ".", Description: "Factory repository root"}},
				Flags: []FlagSchema{
					{Name: "factory-dir", Type: "string", Description: "Path to factory repository root"},
					{Name: "control-repo", Type: "string", Description: "Control GitHub repository (owner/name)"},
					{Name: "window", Type: "string", Default: "24h", Description: "UTC cron lookahead window"},
					{Name: "limit", Type: "int", Default: "15", Description: "Max recent workflow runs to fetch"},
					{Name: "check-runtimes", Type: "bool", Default: "false", Description: "Query live VM runtime health"},
					{Name: "github-api-url", Type: "string", Default: "https://api.github.com", Description: "GitHub REST API base URL"},
					{Name: "no-github", Type: "bool", Default: "false", Description: "Skip GitHub Actions API query"},
					{Name: "json", Type: "bool", Default: "false", Description: "Emit structured JSON output"},
				},
			},
			{
				Name:        "harnesses",
				Usage:       "osf harnesses [--json]",
				Description: "List all built-in coding agent harness adapters, default commands, aliases, and auth modes.",
				Flags:       []FlagSchema{{Name: "json", Type: "bool", Default: "false", Description: "Emit harness catalog as JSON"}},
			},
			{
				Name:        "resolve-dispatch",
				Usage:       "osf resolve-dispatch [flags]",
				Description: "Validate workflow_dispatch inputs against factory.yaml and output a JSON execution plan.",
				Flags: []FlagSchema{
					{Name: "factory-dir", Type: "string", Default: ".", Description: "Path to factory repository root"},
					{Name: "automation", Type: "string", Description: "Automation ID (automations/<id>.md)"},
					{Name: "repo", Type: "string", Description: "Target repository (owner/name)"},
					{Name: "trigger-type", Type: "string", Default: "manual", Description: "Trigger type: manual | webhook | cron"},
					{Name: "webhook-source", Type: "string", Description: "Trigger filename stem under triggers/"},
					{Name: "event", Type: "string", Description: "Webhook event name"},
					{Name: "label", Type: "string", Description: "Optional GitHub label filter"},
					{Name: "external-id", Type: "string", Description: "Optional bounded external reference ID"},
					{Name: "actor-id", Type: "int", Default: "0", Description: "Numeric GitHub actor ID"},
					{Name: "item-number", Type: "int", Default: "0", Description: "Optional issue or PR number"},
					{Name: "runtime", Type: "string", Description: "Optional runtime override"},
					{Name: "github-output", Type: "string", Description: "Optional $GITHUB_OUTPUT file path"},
				},
			},
			{
				Name:        "runtime",
				Usage:       "osf runtime <bootstrap|status|revoke> <runtime-name> [flags]",
				Description: "Manage isolated Linux VM runtimes over SSH, OrbStack, or Lima.",
				Subcommands: []CommandSchema{
					{Name: "bootstrap", Usage: "osf runtime bootstrap <name> [flags]", Description: "Provision /etc/osf/runner-policy.yaml, register runner, and check harnesses"},
					{Name: "status", Usage: "osf runtime status <name> [flags]", Description: "Check policy SHA-256 sync, runner status, and harness auth"},
					{Name: "revoke", Usage: "osf runtime revoke <name> [flags]", Description: "Deregister runner and wipe /etc/osf credentials on VM"},
				},
				Flags: []FlagSchema{
					{Name: "factory-dir", Type: "string", Default: ".", Description: "Path to factory repository root"},
					{Name: "host", Type: "string", Description: "Explicit SSH host override"},
					{Name: "tf-dir", Type: "string", Description: "Terraform/OpenTofu dir for ssh_host output"},
					{Name: "json", Type: "bool", Default: "false", Description: "Emit structured JSON output"},
				},
			},
			{
				Name:        "dashboard",
				Usage:       "osf dashboard [dir] [--host 127.0.0.1] [--port 8787] [--no-github]",
				Description: "Serve a local, read-only, zero-secret Web dashboard for a factory repository.",
				Args:        []ArgSchema{{Name: "dir", Default: ".", Description: "Factory repository root"}},
				Flags: []FlagSchema{
					{Name: "factory-dir", Type: "string", Description: "Named factory directory override"},
					{Name: "control-repo", Type: "string", Description: "Control GitHub repository (owner/name)"},
					{Name: "host", Type: "string", Default: "127.0.0.1", Description: "Bind host (loopback enforced unless --allow-remote)"},
					{Name: "port", Type: "int", Default: "8787", Description: "TCP port to listen on"},
					{Name: "allow-remote", Type: "bool", Default: "false", Description: "Allow binding non-loopback addresses"},
					{Name: "no-github", Type: "bool", Default: "false", Description: "Skip GitHub Actions API query"},
				},
			},
			{
				Name:        "mcp",
				Usage:       "osf mcp [dir]",
				Description: "Run a read-only / dry-run stdio JSON-RPC 2.0 MCP server for coding agents.",
				Args:        []ArgSchema{{Name: "dir", Default: ".", Description: "Default factory repository root"}},
			},
			{
				Name:        "state",
				Usage:       "osf state <list|show|reset> [automation-id] [dir] [--store id] [flags]",
				Description: "Inspect or reset Tier 3 cross-run automation state (cursors & artifact paths) stored on osf-state, an artifacts/<id>.yaml store, or --state-dir.",
				Subcommands: []CommandSchema{
					{Name: "list", Usage: "osf state list [dir] [flags]", Description: "List persisted automation state entries"},
					{Name: "show", Usage: "osf state show <automation-id> [dir] [flags]", Description: "Print cursor, data, and saved artifact paths for one automation"},
					{Name: "reset", Usage: "osf state reset <automation-id> [dir] [flags]", Description: "Delete persisted state and artifacts for one automation"},
				},
				Flags: []FlagSchema{
					{Name: "factory-dir", Type: "string", Default: ".", Description: "Path to factory repository root"},
					{Name: "project", Type: "string", Description: "Project ID override when automation cannot be auto-resolved"},
					{Name: "branch", Type: "string", Default: "osf-state", Description: "Orphan Git state branch name"},
					{Name: "state-dir", Type: "string", Description: "Local state directory path instead of orphan Git branch"},
					{Name: "store", Type: "string", Description: "Artifact store ID from artifacts/<id>.yaml (defaults to automation state.artifacts)"},
					{Name: "json", Type: "bool", Default: "false", Description: "Emit structured JSON output"},
				},
			},
			{
				Name:        "update",
				Usage:       "osf update [--check] [--version tag] [--include-runner] [--json]",
				Description: "Self-update osf from GitHub Releases after verifying checksums.txt SHA-256.",
				Flags: []FlagSchema{
					{Name: "check", Type: "bool", Default: "false", Description: "Check latest version without replacing the binary"},
					{Name: "version", Type: "string", Default: "latest", Description: "Specific release tag to install"},
					{Name: "repo", Type: "string", Default: "ifokeev/open-software-factory", Description: "GitHub release repository"},
					{Name: "include-runner", Type: "bool", Default: "false", Description: "Also update sibling osf-run if present next to osf"},
					{Name: "json", Type: "bool", Default: "false", Description: "Emit structured JSON output"},
				},
			},
			{
				Name:        "completions",
				Usage:       "osf completions <bash|zsh|fish>",
				Description: "Print shell completion script with repo-aware dynamic completions.",
				Args:        []ArgSchema{{Name: "shell", Required: true, Description: "Target shell: bash, zsh, or fish"}},
			},
			{
				Name:        "version",
				Usage:       "osf version [--json]",
				Description: "Print CLI and osfs/0.1 specification versions.",
				Flags:       []FlagSchema{{Name: "json", Type: "bool", Default: "false", Description: "Emit structured JSON output"}},
			},
		},
	}
}

func cmdHelp(args []string, out io.Writer) error {
	asJSON := false
	var target string
	for _, a := range args {
		if a == "--json" {
			asJSON = true
			continue
		}
		if !strings.HasPrefix(a, "-") && target == "" {
			target = a
		}
	}

	cat := cliCatalog()
	if target != "" {
		for _, c := range cat.Commands {
			if c.Name == target {
				if asJSON {
					raw, err := json.MarshalIndent(c, "", "  ")
					if err != nil {
						return err
					}
					fmt.Fprintln(out, string(raw))
					return nil
				}
				printCommandHelp(out, c)
				return nil
			}
		}
		return fmt.Errorf("unknown command %q", target)
	}

	if asJSON {
		raw, err := json.MarshalIndent(cat, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(out, string(raw))
		return nil
	}

	printUsageTo(out)
	return nil
}

func printCommandHelp(w io.Writer, c CommandSchema) {
	fmt.Fprintf(w, "%s — %s\n\nUsage:\n  %s\n", c.Name, c.Description, c.Usage)
	if len(c.Args) > 0 {
		fmt.Fprintln(w, "\nArguments:")
		for _, a := range c.Args {
			fmt.Fprintf(w, "  %-16s %s\n", a.Name, a.Description)
		}
	}
	if len(c.Flags) > 0 {
		fmt.Fprintln(w, "\nFlags:")
		for _, f := range c.Flags {
			fmt.Fprintf(w, "  --%-16s (%s) %s\n", f.Name, f.Type, f.Description)
		}
	}
	if len(c.Subcommands) > 0 {
		fmt.Fprintln(w, "\nSubcommands:")
		for _, s := range c.Subcommands {
			fmt.Fprintf(w, "  %-14s %s\n", s.Name, s.Description)
		}
	}
}
