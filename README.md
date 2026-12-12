# Open Software Factory

`osfs/0.1` · Go 1.24+ · Cloudflare Workers (`cf` CLI) · Terraform / OpenTofu

A declarative, Git-native control plane for running subscription-backed coding CLIs (`codex`, `claude-code`) inside isolated Linux VMs—orchestrated by GitHub Actions and triggered by a thin Cloudflare Worker.

## How it works

```mermaid
flowchart LR
  A["Target Repo Events / UTC Cron"] -->|"HMAC webhook or 1m trigger"| B["Cloudflare Ingress Worker<br/>(IngressGuardDO · zero secrets)"]
  B -->|"workflow_dispatch (ref pointers only)"| C["Private Control Repo<br/>(GitHub Actions: plan -> approve -> execute)"]
  C -->|"Self-hosted runner job"| D["Isolated Linux VM<br/>(osf-broker -> osf-agent: codex / claude-code)"]
  D -->|"1h single-repo App token · blocks .github/workflows"| E["Draft PR on factory/*"]
```

Your private factory repository is the single source of truth. Signed commits to `main` define which repositories can be modified, which GitHub actors may trigger runs, which secrets each project receives, and which automations respond to webhooks or schedules.

## Highlights

- **Subscription-backed CLI runners:** Run `codex` or `claude-code` on your own local (OrbStack/Lima) or remote Linux VMs using isolated CLI subscriptions instead of paying per-token API markups.
- **Three-user VM isolation:** A privileged `osf-broker` fetches secrets, clones the target repo, and drops privileges via `sudo -n -u osf-agent` so the coding agent never sees master vault tokens or GitHub App keys.
- **Git-native `osfs/0.1` spec:** Declare projects, secret providers, runtimes, markdown automations, and global `SKILL.md` bundles in one signed repository with JSON Schema validation.
- **Zero-knowledge Cloudflare ingress:** One Worker and one SQLite Durable Object (`IngressGuardDO`) verify webhook HMAC signatures, enforce an actor allowlist, deduplicate deliveries, rate-limit per project, and dispatch reference-only inputs.
- **Eight scoped secret providers + redaction:** Resolve secrets on the host from `1password`, `sops`, `os-keychain`, `env`, `aws-secrets-manager`, `bitwarden`, `vault`, or `gcp-secret-manager`, inject by env or `0600` ephemeral file, and scrub leaked plaintext, base64, and URL-encoded forms from logs.
- **Draft-PR guardrails:** Every run pushes only to `factory/*` branches, refuses changes to `.github/workflows/**` or protected branches, and opens a Draft PR for human review.

## What a factory looks like

```text
my-factory/
├── factory.yaml                 # Projects, allowed actors, GitHub App & secret providers
├── runtimes/local.yaml          # Registered VM host, harnesses, runner labels, project allowlist
├── automations/fix-issue.md     # Markdown prompt + YAML triggers (github / cron / manual)
├── skills/pr-hygiene/SKILL.md   # Global skills (repo-local .agents/.codex/.claude skills win)
└── .github/workflows/           # validate-factory.yml, factory-dispatch.yml, deploy-ingress.yml
```

Example automation (`automations/fix-issue.md`):

```markdown
---
enabled: true
project: my-app
runtime: local
harness: codex
concurrency: queue
timeout: 30m
triggers:
  - type: github
    event: issue_labeled
    label: "autopilot"
  - type: manual
---
Investigate the requested issue in `myorg/my-app`, implement a minimal verified fix,
run all relevant tests and checks, and open a draft pull request on a `factory/*` branch.
```

## Installation

Install `osf` and `osf-run` from GitHub Releases (verifies `checksums.txt` SHA-256 automatically):

```bash
curl -fsSL https://raw.githubusercontent.com/ifokeev/open-software-factory/main/scripts/install.sh | sh
```

Or install directly with Go (`1.24+`):

```bash
go install github.com/ifokeev/open-software-factory/cmd/osf@latest
go install github.com/ifokeev/open-software-factory/cmd/osf-run@latest
```

> [!NOTE]
> While the repository is private, unauthenticated `curl` and `go install` cannot fetch release assets. Run `./scripts/install.sh` from a clone (it falls back automatically to `gh release download` using your authenticated `gh` CLI) or run `make install` to build and install into `~/.local/bin`.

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
| **Concepts** | [Architecture](./docs/architecture.md) | End-to-end lifecycle, Worker-to-Runner flow, skills precedence, and concurrency |
| **Concepts** | [Security Model](./docs/security.md) | Trust zones, `/etc/osf/runner-policy.yaml`, env scrubbing, and adversarial test suite |
| **How-to** | [GitHub Control Plane Setup](./docs/github-setup.md) | Private repo hardening, Target-Repo GitHub App, branch rulesets, and Environments |
| **How-to** | [Runtimes & VM Provisioning](./docs/runtimes.md) | Local (OrbStack/Lima) and remote VPS setup, `osf runtime bootstrap|status|revoke` |
| **How-to** | [Cloudflare Ingress Setup](./docs/cloudflare-setup.md) | Deploying `cloudflare-ingress/` with `cf` CLI, secrets, webhooks, and CI sync |
| **How-to** | [Headscale Setup](./docs/headscale-setup.md) | Optional micro-VPS overlay network, gray-cloud DNS, asymmetric ACLs, and R2 backups |
| **Reference** | [`osfs/0.1` Spec Reference](./docs/spec-reference.md) | Complete schema reference for `factory.yaml`, runtimes, automations, skills, and providers |
| **Reference** | [CLI Reference](./docs/cli-reference.md) | Every subcommand and flag for `osf` and `osf-run` |

## Repository Layout & Development

| Path | Description |
| --- | --- |
| `cmd/osf/`, `cmd/osf-run/` | Operator CLI (`osf`) and privilege-dropping runtime broker (`osf-run`) |
| `internal/` | Core packages: `spec`, `policy`, `secrets`, `harness`, `bootstrap`, `scaffold`, `githubapp` |
| `schemas/` | Canonical JSON Schema Draft 2020-12 definitions for `osfs/0.1` |
| `template/` | Starter factory files embedded into the `osf` binary (`osf init`) |
| `cloudflare-ingress/` | Cloudflare Worker + SQLite `IngressGuardDO` Durable Object (`cf` CLI + Vite) |
| `infra/terraform/` | `osf-linux-vm` and `osf-headscale` modules plus `local-vm`, `hetzner`, and `headscale-hetzner` examples |
| `scripts/` | Checksum-verifying POSIX installer (`install.sh`) |
| `.github/workflows/` | CI and tagged GitHub Release automation (`v*`) |
| `tests/security/` | Adversarial security test suite |

Common development and release targets:

```bash
make build          # Build static ./bin/osf and ./bin/osf-run for the host OS
make install        # Build and install osf + osf-run into ~/.local/bin (override with PREFIX=...)
make test-all       # Run go vet, Go race tests, Cloudflare Worker typecheck + tests, and Terraform checks
make test-security  # Run the adversarial security suite in tests/security/
make build-all      # Cross-compile static CGO_ENABLED=0 binaries (darwin/linux, arm64/amd64)
```

To publish a tagged release with prebuilt binaries and `checksums.txt`, push a `v*` tag (`git tag v0.1.0 && git push origin v0.1.0`); [.github/workflows/release.yml](./.github/workflows/release.yml) builds all four platforms and creates the GitHub Release.
