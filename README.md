# Open Software Factory (`open-software-factory`)

Declarative, zero-trust, Git-native software factory (`osfs/0.1`) for running autonomous development tasks with local subscription-backed coding CLIs (`codex`, extensible to `claude-code`) inside isolated Linux VMs—orchestrated by GitHub Actions and triggered by a tiny Cloudflare Ingress Worker.

## Components

- `schemas/` — Canonical JSON Schema 2020-12 specifications for `osfs/0.1` (`factory.yaml`, `runtimes/*.yaml`, `automations/*.md`, `runner-policy.yaml`, `manifest.json`).
- `cmd/osf/` — Operator CLI (`init`, `validate`, `compile`, `runtime bootstrap|status|revoke`, `version`).
- `cmd/osf-run/` — Runtime broker & privilege-dropping runner (`osf-broker` -> `osf-agent`) with multi-provider secret resolution and streaming output redaction.
- `template/` — Starter factory repository scaffolded by `osf init`.
- `cloudflare-ingress/` — Tiny zero-knowledge Cloudflare Worker (`cf` CLI) + SQLite `IngressGuardDO` Durable Object + 1-minute Cron Trigger ([Cloudflare setup](./docs/cloudflare-setup.md)).
- `infra/terraform/` — Hardened Ubuntu 24.04 LTS VM module (`osf-linux-vm`) with 3-user privilege separation (`osf-admin`, `osf-broker`, `osf-agent`), deny-all inbound UFW, and optional self-hosted Headscale module (`osf-headscale`, [Headscale setup](./docs/headscale-setup.md)).
- `tests/security/` — Automated adversarial security verification suite (secret exfiltration drills, forged dispatch checks, fork/workflow guards, asymmetric mesh ACL & cloud-init audits).

## Documentation

- [docs/github-setup.md](./docs/github-setup.md) — GitHub Control Plane, Target-Repo App, and Environments setup
- [docs/cloudflare-setup.md](./docs/cloudflare-setup.md) — Cloudflare Ingress Bridge deployment with `cf`
- [docs/headscale-setup.md](./docs/headscale-setup.md) — Optional self-hosted Headscale micro-VPS + R2 Litestream backups

## Quick Start

```bash
# Build static binaries & run all checks
make build
make test-all

# Level 1: Scaffold, validate, compile, and dry-run locally
./bin/osf init my-factory
./bin/osf validate my-factory
./bin/osf compile my-factory --out my-factory/manifest.json
./bin/osf-run --factory-dir my-factory --automation fix-issue --repo myorg/my-app --actor-id 12345 --dry-run
```
