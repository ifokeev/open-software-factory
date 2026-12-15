# Open Software Factory Documentation

Documentation is organized by purpose so you can jump straight to a conceptual overview, a step-by-step setup guide, or exact schema and CLI references.

## Concepts

- [Architecture](./architecture.md) — Execution lifecycle, why GitHub Actions + Cloudflare Workers fit together, skill resolution precedence, and concurrency/approval semantics.
- [Security Model](./security.md) — Trust boundaries, three-user VM isolation, host-immutable runner policy, secret scrubbing/redaction, and the adversarial security suite.

## Setup & Operations

- [GitHub Control Plane Setup](./github-setup.md) — Harden your private factory repository, create the scoped Target-Repo GitHub App, configure target branch rulesets, and add optional Environment approval gates.
- [Coding Agent Harnesses](./harnesses.md) — Configure `codex`, `claude-code`, `antigravity`, `muse`, `deepseek`, `opencode`, `gemini`, `aider`, `goose`, `amp`, `cline`, `cursor`, `copilot`, or `custom` CLI runners.
- [Runtimes & VM Provisioning](./runtimes.md) — Set up local (OrbStack/Lima) or remote (Hetzner/Terraform) Ubuntu VMs and manage them with `osf runtime bootstrap`, `status`, and `revoke`.
- [Secrets Configuration](./secrets.md) — Configure `secrets/<id>.yaml` providers (1Password, SOPS + age, env, Vault, AWS/GCP, Bitwarden, OS Keychain), wire `factory.yaml` URIs, and test locally.
- [Cloudflare Ingress Setup](./cloudflare-setup.md) — Deploy the `cloudflare-ingress/` Worker using the `cf` CLI, configure secrets, wire GitHub webhooks, and automate CI deployments.
- [Headscale Setup](./headscale-setup.md) — *(Optional)* Deploy a private WireGuard control server micro-VPS with Caddy TLS, one-way ACLs, and continuous R2 SQLite backups.

## Reference

- [`osfs/0.1` Spec Reference](./spec-reference.md) — Every field in `factory.yaml`, `secrets/*.yaml`, `triggers/*.yaml`, `runtimes/*.yaml`, `automations/*.md`, `skills/*/SKILL.md`, all 8 secret providers, `runner-policy.yaml`, and `manifest.json`.
- [CLI Reference](./cli-reference.md) — Subcommands, flags, and defaults for `osf` and `osf-run`.

## Recommended Rollout Path

1. **Level 1 — Local dry-run:** Run `osf init`, `osf validate`, `osf compile`, and `osf-run --dry-run` locally with no cloud accounts or VMs.
2. **Level 2 — Control repo + local VM:** Harden a private GitHub repo ([GitHub Setup](./github-setup.md)), commission an OrbStack or Lima Linux VM ([Runtimes](./runtimes.md)), and trigger automations manually from GitHub Actions.
3. **Level 3 — Cloudflare ingress:** Deploy `cloudflare-ingress/` ([Cloudflare Setup](./cloudflare-setup.md)) for automated webhook routing, replay protection, and 1-minute UTC cron triggers.
4. **Level 4 — Remote VPS + private mesh:** Provision cloud VMs via `infra/terraform/modules/osf-linux-vm` behind Tailscale Free or self-hosted Headscale ([Headscale Setup](./headscale-setup.md)) with zero public inbound ports.
