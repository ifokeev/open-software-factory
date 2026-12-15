<p align="center">
  <a href="https://open-software-factory.dev">
    <img src="./docs/assets/header.webp" alt="Open Software Factory — Git-native autonomous coding workflows" width="100%" />
  </a>
</p>

# Open Software Factory

[open-software-factory.dev](https://open-software-factory.dev) · `osfs/0.1` · Go 1.24+ · Cloudflare Workers (`cf` CLI) · Terraform / OpenTofu

A declarative, Git-native control plane for running subscription-backed and self-hosted coding CLIs (`codex`, `claude-code`, `antigravity`, `muse`, `deepseek`, `opencode`, `gemini`, `aider`, `goose`, `amp`, `cline`, `cursor`, `copilot`, or `custom`) inside isolated Linux VMs—orchestrated by GitHub Actions and triggered by a thin Cloudflare Worker.

## Why Open Software Factory

<p align="center">
  <img src="./docs/assets/why-osf.webp" alt="Why Open Software Factory — Put your Codex and Claude Code on autopilot: 01 You assign work (autopilot issue label, Sentry alerts, or cron), 02 Your isolated Linux VM runs codex or claude-code on your existing subscription, 03 You review and merge a ready Draft PR (tests pass, main locked, human review) — delivering $0 per-token API bills, safe execution while you sleep, and one repo for all projects" width="100%" />
</p>

## How it works

<p align="center">
  <img src="./docs/assets/how-it-works.webp" alt="How Open Software Factory works: 01 TRIGGER on Cloudflare (triggers/*.yaml) to 02 DISPATCH on GitHub Actions (factory.yaml and automations/*.md) to 03 IMPLEMENT on Isolated Linux VM (runtimes/*.yaml, secrets/*.yaml, skills/*/SKILL.md), all driven by a signed osfs/0.1 declarative YAML spec" width="100%" />
</p>

Your private factory repository is the single source of truth. Signed commits to `main` define which repositories can be modified, which GitHub actors may trigger runs, which secrets each project receives, and which automations respond to webhooks or schedules.

## Highlights

- **Multi-agent CLI runners (`13` built-in + `custom`):** Run `codex`, `claude-code`, `antigravity`, `muse`, `deepseek`, `opencode`, `gemini`, `aider`, `goose`, `amp`, `cline`, `cursor`, `copilot`, or any `custom` coding CLI on your own local (OrbStack/Lima) or remote Linux VMs using isolated subscriptions instead of paying per-token API markups.
- **Three-user VM isolation:** A privileged `osf-broker` fetches secrets, clones the target repo, and drops privileges via `sudo -n -u osf-agent` so the coding agent never sees master vault tokens or GitHub App keys.
- **Git-native `osfs/0.1` spec:** Declare projects, `secrets/` providers, Cloudflare `triggers/` (webhooks & UTC crons), runtimes, markdown automations, and global `SKILL.md` bundles in one signed repository with JSON Schema validation.
- **Zero-knowledge Cloudflare ingress + dashboard:** One Worker and one SQLite Durable Object (`IngressGuardDO`) verify GitHub or generic HMAC/Bearer webhooks (`POST /webhooks/<name>`), enforce allowlists and rate limits, deduplicate deliveries, run 1-minute UTC crons, dispatch reference-only inputs, and serve a read-only Cloudflare Access dashboard with filterable **Webhook & Cron Logs**.
- **Eight scoped secret providers + redaction:** Resolve secrets on the host from `1password`, `sops`, `os-keychain`, `env`, `aws-secrets-manager`, `bitwarden`, `vault`, or `gcp-secret-manager`, inject by env or `0600` ephemeral file, and scrub leaked plaintext, base64, and URL-encoded forms from logs.
- **Draft-PR guardrails:** Every run pushes only to `factory/*` branches, refuses changes to `.github/workflows/**` or protected branches, and opens a Draft PR for human review.

## What a factory looks like

```text
my-factory/
├── AGENTS.md                    # Operator assistant instructions for this control repo
├── .agents/skills/              # Local config skill (configure-factory) for editing YAML/MD specs
├── factory.yaml                 # Projects, allowed actors, GitHub App & defaults
├── secrets/                     # Provider specs (*.yaml) & SOPS *.enc.yaml (no plaintext)
├── triggers/                    # Shared Cloudflare webhooks & UTC cron schedules
├── runtimes/local.yaml          # Registered VM host, harnesses, runner labels, project allowlist
├── automations/fix-issue.md     # Markdown prompt + named trigger refs (triggers/*.yaml / manual)
├── skills/                      # Global target-repo skills (pr-hygiene, conventional-commits; repo-local wins)
└── .github/workflows/           # validate-factory.yml, factory-dispatch.yml, deploy-ingress.yml
```

Example automation (`automations/fix-issue.md`):

<!-- osf-schema: automation -->
```markdown
---
enabled: true
project: my-app
runtime: local
harness: codex
concurrency: queue
timeout: 30m
triggers:
  - name: github
    event: issue_labeled
    label: "autopilot"
  - manual
---
Investigate the requested issue in `myorg/my-app`, implement a minimal verified fix,
run all relevant tests and checks, and open a draft pull request on a `factory/*` branch.
```

## Installation

Install `osf` and `osf-run` from GitHub Releases (verifies `checksums.txt` SHA-256 automatically):

```bash
curl -fsSL https://open-software-factory.dev/install.sh | sh
```

Or install directly with Go (`1.24+`):

```bash
go install github.com/ifokeev/open-software-factory/cmd/osf@latest
go install github.com/ifokeev/open-software-factory/cmd/osf-run@latest
```

> [!NOTE]
> While the repository is private, unauthenticated `curl` and `go install` cannot fetch release assets. Run `./scripts/install.sh` from a clone (it falls back automatically to `gh release download` using your authenticated `gh` CLI) or see [Building and Testing](./CONTRIBUTING.md#building-and-testing) to install from source via `make install`.

## Quick Start

### Prerequisites

- `osf` and `osf-run` installed on your `$PATH` (or **Go 1.24+** to build from source)
- **Node.js 22+** *(only if deploying the Cloudflare Ingress Worker)*
- **Terraform or OpenTofu** *(only if provisioning cloud VMs or Headscale via `infra/terraform/`)*

### 1. Scaffold, validate, and dry-run locally

```bash
# Scaffold a starter factory repository
osf init my-factory

# Validate factory.yaml, runtimes/*.yaml, automations/*.md, and skills/*/SKILL.md
osf validate my-factory

# Compile deterministic routing & cron manifest for Cloudflare
osf compile my-factory --out my-factory/manifest.json

# Dry-run the broker execution plan locally
osf-run \
  --factory-dir my-factory \
  --automation fix-issue \
  --repo myorg/my-app \
  --actor-id 12345 \
  --dry-run
```

### 2. Roll out end-to-end

Once your local dry-run succeeds, follow the setup guides in order:

1. Push `my-factory/` to a private repository and create the Target-Repo GitHub App — [GitHub Control Plane Setup](./docs/github-setup.md)
2. Provision an OrbStack/Lima VM or Hetzner VPS and run `osf runtime bootstrap` — [Runtimes & VM Provisioning](./docs/runtimes.md)
3. Deploy the Cloudflare Worker and wire webhooks — [Cloudflare Ingress Setup](./docs/cloudflare-setup.md)
4. *(Optional)* Add a private WireGuard mesh for remote runners — [Self-Hosted Headscale Setup](./docs/headscale-setup.md)

## Documentation

Full guides and schemas live in [docs/](./docs/README.md):

| Section | Document | Purpose |
| --- | --- | --- |
| **Concepts** | [Architecture](./docs/architecture.md) | Visual webhook flow, Worker-to-Runner lifecycle, Webhook & Cron Logs, and skills precedence |
| **Concepts** | [Security Model](./docs/security.md) | Visual secret-boundary map, `secrets/` validation, `/etc/osf/runner-policy.yaml`, and adversarial tests |
| **How-to** | [GitHub Control Plane Setup](./docs/github-setup.md) | Private repo hardening, Target-Repo GitHub App, branch rulesets, and Environments |
| **How-to** | [Coding Agent Harnesses](./docs/harnesses.md) | Configure built-in harnesses (`codex`, `claude-code`, `antigravity`, `muse`, `deepseek`, `opencode`, `gemini`, etc.) and `custom` CLIs |
| **How-to** | [Runtimes & VM Provisioning](./docs/runtimes.md) | Local (OrbStack/Lima) and remote VPS setup, `osf runtime bootstrap|status|revoke` |
| **How-to** | [Secrets Configuration](./docs/secrets.md) | Configure `secrets/*.yaml` backends (1Password, SOPS, Vault, etc.) and `factory.yaml` URIs |
| **How-to** | [Cloudflare Ingress Setup](./docs/cloudflare-setup.md) | Deploying `cloudflare-ingress/` with `cf` CLI, secrets, webhooks, and CI sync |
| **How-to** | [Headscale Setup](./docs/headscale-setup.md) | Optional micro-VPS overlay network, gray-cloud DNS, asymmetric ACLs, and R2 backups |
| **Reference** | [`osfs/0.1` Spec Reference](./docs/spec-reference.md) | Complete schema reference for `factory.yaml`, runtimes, automations, skills, and providers |
| **Reference** | [CLI Reference](./docs/cli-reference.md) | Every subcommand and flag for `osf` and `osf-run` |

## Security

See [Security Model](./docs/security.md) for trust boundaries, host-immutable runner policies, secret scrubbing, and how to run `make test-security`.

## Contributing

See [CONTRIBUTING.md](./CONTRIBUTING.md) for local build instructions, test targets, repository layout, and release workflows.

<p align="center">
  <img src="./docs/assets/footer.webp" alt="Open Software Factory — Own your autonomous coding workflows (osfs/0.1)" width="100%" />
</p>
