# `osfs/0.1` Specification Reference

Canonical JSON Schema Draft 2020-12 definitions live in [../schemas/](../schemas/factory.schema.json). Every YAML/Markdown file accepts optional `x-*` extension fields.

## Factory Directory Layout

| Path | Role | Schema |
| --- | --- | --- |
| `factory.yaml` | Root config: GitHub App, allowed actors, projects, defaults, optional mesh | [factory.schema.json](../schemas/factory.schema.json) |
| `secrets/<id>.yaml` | Scoped secret provider definitions (zero plaintext credentials) | [secret-provider.schema.json](../schemas/secret-provider.schema.json) |
| `secrets/*.enc.yaml` | Optional Git-committed SOPS-encrypted files (validated to require `sops:` + `ENC[...]`) | — |
| `triggers/<name>.yaml` | Reusable Cloudflare webhooks (`type: webhook`) & UTC crons (`type: cron`) | [trigger.schema.json](../schemas/trigger.schema.json) |
| `runtimes/<name>.yaml` | Registered VM execution hosts, harness binaries, runner labels, allowed projects | [runtime.schema.json](../schemas/runtime.schema.json) |
| `automations/<id>.md` | YAML frontmatter (triggers, project, concurrency) + Markdown prompt body | [automation.schema.json](../schemas/automation.schema.json) |
| `skills/<slug>/SKILL.md` | Global skills staged read-only into `CODEX_HOME/skills` when not overridden locally | — |
| `manifest.json` | Compiled secret-free webhooks, routing & cron schedule consumed by Cloudflare Ingress | [manifest.schema.json](../schemas/manifest.schema.json) |
| `/etc/osf/runner-policy.yaml` | Host-immutable policy written by `osf runtime bootstrap` and enforced by `osf-run` | [runner-policy.schema.json](../schemas/runner-policy.schema.json) |

## `factory.yaml`

Top-level keys:

| Key | Required | Description |
| --- | --- | --- |
| `schemaVersion` | Yes | Must be `"osfs/0.1"`. |
| `name` | Yes | Non-empty factory name. |
| `github` | Yes | `allowedActorIds` (required non-empty array of positive GitHub user IDs), `branchPrefix` (default `"factory/"`), `draftPrOnly` (default `true`), plus optional `appId` and `appPrivateKeyRef` (`<provider-id>://<path>`). |
| `projects` | Yes | Map of project IDs (`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`) to target repositories (`owner/name`), `defaultRuntime`, and optional `secrets` allowlist. |
| `defaults` | Yes | `harness` (string), `timeout` (Go duration string like `30m` or `1h`), `maxConcurrentRuns` (integer `>= 1`). |
| `mesh` | No | Optional `controlUrl` (empty string for Tailscale Free, HTTPS URL for Headscale) and `operatorGroup` (e.g. `group:operators`). |

### Project Secrets Syntax (`projects.<id>.secrets`)

Each key under `projects.<id>.secrets` must match `^[A-Z_][A-Z0-9_]*$`. Values support two forms:

- **Shorthand URI string** (defaults to `inject: env`):

  ```yaml
  secrets:
    NPM_TOKEN: "op-app://npm/token"
  ```

- **Explicit injection object** (`inject: env` or `inject: file` written `0600` to an ephemeral file and shredded on exit):

  ```yaml
  secrets:
    SIGNING_KEY:
      ref: "sops-prod://keys/signing"
      inject: file
  ```

## Secret Providers

All secret references use `<provider-id>://<path>` and cannot escape the provider's configured vault, prefix, project, or file ceiling (`..` path segments are rejected).

| `type` | Required fields | Optional fields | Reference path mapping & backend CLI/lookup |
| --- | --- | --- | --- |
| `1password` | `vault` | — | `op read --no-newline "op://<vault>/<path>"` |
| `sops` | `file` | — | `sops -d --extract '["seg1"]["seg2"]' <file>` |
| `os-keychain` | `servicePrefix` | — | macOS `security find-generic-password` / Linux `secret-tool lookup` with `service=<servicePrefix>-<firstSeg>`, `account=<secondSeg or default>` |
| `env` | `prefix` | — | Reads host env var `<prefix>` + uppercased `<path>` (`/` `.` `-` normalized to `_`) |
| `aws-secrets-manager` | `region`, `prefix` | — | `aws secretsmanager get-secret-value --region <region> --secret-id "<prefix><path>"` |
| `bitwarden` | `projectId` | — | `bws secret list <projectId> --output json` matched where `key == <path>` |
| `vault` | `mount`, `prefix` | `address` | `vault kv get -mount=<mount> -field=<field> <prefix>/<path>` (use `<path>#<field>`, defaults to field `value`) |
| `gcp-secret-manager` | `projectId`, `prefix` | — | `gcloud secrets versions access latest --project=<projectId> --secret="<prefix><path-with-dashes>"` |

## `secrets/` (`secrets/<id>.yaml` & `secrets/*.enc.yaml`)

Each provider file under `secrets/<id>.yaml` defines one scoped backend referenced by `<id>://<path>` URIs in `factory.yaml`. Plaintext `.env`, `.key`, `.pem`, or unencrypted files in `secrets/` are rejected by `osf validate`. Any `secrets/*.enc.yaml` file must contain a top-level `sops:` encryption metadata block and `ENC[...]` encrypted leaf values.

## `triggers/<name>.yaml`

Defines one Cloudflare trigger entry—either a webhook endpoint (`POST /webhooks/<name>`) or a shared UTC cron schedule. The filename stem becomes `<name>` (`manual` is reserved for built-in GitHub Actions manual dispatch and `triggers/manual.yaml` is rejected):

| Key | Required | Description |
| --- | --- | --- |
| `type` | Yes | `"webhook"` or `"cron"`. |
| `enabled` | No | Boolean (default `true`). Disabling a trigger suppresses all automations referencing it. |
| `description` | No | Freeform summary. |
| `cron` | If `cron` | 5-field UTC cron expression (for example `"0 6 * * 1-5"`). |
| `provider` | If `webhook` | `"generic"` (HMAC-SHA256 or Bearer for external tools) or `"github"` (built-in GitHub App parser). |
| `auth` | If `webhook` | `secretBinding` (Cloudflare secret name), `type` (`"hmac-sha256"` or `"bearer"`), plus `signatureHeader`, `signaturePrefix`, or `authHeader`. |
| `deliveryIdHeader` | No | *(generic webhook only)* Header for `IngressGuardDO` deduplication (defaults to body SHA-256). |
| `eventHeader` / `eventField` | No | *(generic webhook only)* Header or dotted JSON path extracting the short event token. |
| `externalIdField` | No | *(generic webhook only)* Dotted JSON path extracting a bounded ID (`^[a-zA-Z0-9._:/-]{1,128}$`). |
| `rateLimitPerHour` | No | Optional hourly `IngressGuardDO` cap override (webhook only). |

## `runtimes/<name>.yaml`

Defines one execution VM. The filename stem becomes `<name>`.

| Key | Required | Allowed values / format |
| --- | --- | --- |
| `description` | No | Freeform string. |
| `location` | Yes | `"local"` or `"remote"`. |
| `os` | Yes | `"linux"` or `"macos"`. |
| `arch` | Yes | `"arm64"` or `"x86_64"`. |
| `slots` | Yes | Integer `>= 1`. |
| `isolation` | Yes | `"vm"`, `"container"`, or `"dedicated-user"`. |
| `runnerLabels` | Yes | Non-empty unique string list (used for GitHub Actions `runs-on`). |
| `harnesses` | Yes | Map of harness name (`codex`, `claude-code`, etc.) to `{command, authMode: subscription|api-key, sandboxMode: read-only|workspace-write|danger-full-access, model?}`. |
| `projects` | Yes | Non-empty unique list of project IDs permitted to execute on this runtime. |
| `ssh` | No | Optional `{host?, user?, transport?: auto|ssh|orb|lima}`. |

## `automations/<id>.md`

Consists of YAML frontmatter delimited by `---` followed by the Markdown task prompt.

| Frontmatter key | Required | Description |
| --- | --- | --- |
| `enabled` | No | Boolean (default `true`). |
| `project` | Yes | Key in `factory.yaml` `projects`. |
| `runtime` | No | Overrides `project.defaultRuntime`. |
| `harness` | No | Overrides `defaults.harness`. |
| `concurrency` | Yes | `"queue"`, `"cancel"`, or `"ignore"`. |
| `timeout` | No | Overrides `defaults.timeout` (`30m`, `1h`, etc.). |
| `approvalEnvironment` | No | GitHub Environment name paused before execution for human review (required for generic webhooks unless `trustCloudflareHmac: true`). |
| `trustCloudflareHmac` | No | Explicit boolean opt-out allowing generic Cloudflare webhooks to execute without `approvalEnvironment`. |
| `triggers` | Yes | Non-empty list of trigger objects (see below). |

Supported `triggers` entries in `automations/<id>.md`:

- **Shorthand string** (for shared cron schedules, unfiltered webhooks, or built-in manual runs):
  ```yaml
  triggers:
    - weekday-morning    # triggers/weekday-morning.yaml
    - deploy-hook        # triggers/deploy-hook.yaml
    - manual             # built-in workflow_dispatch
  ```
- **Filter object** (for webhook endpoints that filter by `event` and optional `label`):
  ```yaml
  triggers:
    - name: github       # triggers/github.yaml
      event: issue_labeled
      label: "autopilot"
    - name: sentry       # triggers/sentry.yaml
      event: issue.created
  ```
  - `event` and `label` are forbidden on `cron` and `manual` triggers.
  - `label` is forbidden on `provider: generic` webhook triggers.

## `skills/<slug>/SKILL.md`

Every directory under `skills/<slug>/` must contain `SKILL.md` with YAML frontmatter:

```yaml
---
name: pr-hygiene
description: Keep diffs minimal, run documented tests and linters, and deliver draft PRs on factory/* branches.
---
```

At run time, if the target repository contains `.agents/skills/<slug>`, `.codex/skills/<slug>`, or `.claude/skills/<slug>`, the repo-local skill takes precedence and the global `<slug>` is skipped. Otherwise `skills/<slug>` is copied read-only (`0444` files, `0555` scripts/directories).

## Host Policy (`/etc/osf/runner-policy.yaml`) & `manifest.json`

- **Runner policy** ([runner-policy.schema.json](../schemas/runner-policy.schema.json)): Written by `osf runtime bootstrap` (`0644 root:root`) with `runtimeName`, optional `controlRepo`, `allowedRepos`, `allowedActorIds`, `allowedHarnesses`, `workdirRoot`, `branchPrefix`, `draftPrOnly`, and `specSha256`.
- **Compiled manifest** ([manifest.schema.json](../schemas/manifest.schema.json)): Produced by `osf compile` with `schemaVersion`, `factoryName`, `specSha256`, `allowedActorIds`, `webhooks`, `triggers`, `runtimes` (zero SSH coordinates or commands), `projects` (`secretCount` only), zero-knowledge `inventory` (`secretProvidersCount`, `secretProviderTypes`, `projectSecretsCount`, `globalSkills`, `allowedActorsCount`), `routes`, `cronJobs`, and `automations` metadata. Contains zero prompts, vaults, URIs, or secrets (only Worker secret binding names).
