# `osfs/0.1` Specification Reference

Canonical JSON Schema Draft 2020-12 definitions live in [../schemas/](../schemas/factory.schema.json). Every YAML/Markdown file accepts optional `x-*` extension fields.

## Factory Directory Layout

| Path | Role | Schema |
| --- | --- | --- |
| `factory.yaml` | Root config: GitHub App, allowed actors, projects, defaults, optional mesh | [factory.schema.json](../schemas/factory.schema.json) |
| `secrets/<id>.yaml` | Scoped secret provider definitions (zero plaintext credentials) | [secret-provider.schema.json](../schemas/secret-provider.schema.json) |
| `secrets/*.enc.yaml` | Optional Git-committed SOPS-encrypted files (validated to require `sops:` + `ENC[...]`) | — |
| `triggers/<name>.yaml` | Reusable Cloudflare webhooks (`type: webhook`) & UTC crons (`type: cron`) | [trigger.schema.json](../schemas/trigger.schema.json) |
| `artifacts/<id>.yaml` | Pluggable external artifact & cross-run state stores (zero plaintext secrets) | [artifact-store.schema.json](../schemas/artifact-store.schema.json) |
| `runtimes/<name>.yaml` | Registered VM execution hosts, harness binaries, runner labels, allowed projects | [runtime.schema.json](../schemas/runtime.schema.json) |
| `automations/<id>.md` | YAML frontmatter (triggers, project, concurrency) + Markdown prompt body | [automation.schema.json](../schemas/automation.schema.json) |
| `skills/<slug>/SKILL.md` | Global skills staged read-only into `CODEX_HOME/skills` when not overridden locally | — |
| `manifest.json` | Compiled secret-free webhooks, routing & cron schedule consumed by Cloudflare Ingress | [manifest.schema.json](../schemas/manifest.schema.json) |
| `/etc/osf/runner-policy.yaml` | Host-immutable policy written by `osf runtime bootstrap` and enforced by `osf-run` | [runner-policy.schema.json](../schemas/runner-policy.schema.json) |

## `factory.yaml`

Top-level keys:

<!-- BEGIN:SCHEMA_TABLE factory.schema.json -->
| Key | Type / Values | Required | Description |
| --- | --- | --- | --- |
| `schemaVersion` | `osfs/0.1` | Yes | Open Software Factory Spec version. |
| `name` | string | Yes | Human-readable factory name. |
| `github` | object | Yes | Control-plane GitHub App settings, actor allowlist (`allowedActorIds`), branch prefix, and Draft PR guardrails. |
| `projects` | object | Yes | Target repositories managed by this factory. |
| `defaults` | object | Yes | Default harness, timeout, and concurrency cap inherited by automations. |
| `mesh` | object | No | Optional Tailscale Free or self-hosted Headscale overlay configuration. |
<!-- END:SCHEMA_TABLE -->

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

<!-- BEGIN:SCHEMA_TABLE secret-provider.schema.json -->
| Key | Type / Values | Required | Description |
| --- | --- | --- | --- |
| `description` | string | No | Optional human-readable description of this secret provider. |
| `type` | `1password`, `sops`, `os-keychain`, `env`, `aws-secrets-manager`, `bitwarden`, `vault`, `gcp-secret-manager` | Yes | Secret backend type (zero plaintext credentials stored in YAML). |
| `vault` | string | If `type=1password` | 1Password vault ceiling (required for type=1password). |
| `file` | string | If `type=sops` | Encrypted SOPS file path (required for type=sops). |
| `servicePrefix` | string | If `type=os-keychain` | OS keychain service prefix ceiling (required for type=os-keychain). |
| `prefix` | string | If `type=env`, `type=aws-secrets-manager`, `type=vault`, `type=gcp-secret-manager` | Environment variable or secret prefix ceiling (required for env, aws-secrets-manager, vault, and gcp-secret-manager). |
| `region` | string | If `type=aws-secrets-manager` | AWS region (required for type=aws-secrets-manager). |
| `projectId` | string | If `type=bitwarden`, `type=gcp-secret-manager` | Project ID ceiling (required for type=bitwarden and type=gcp-secret-manager). |
| `mount` | string | If `type=vault` | KV secrets engine mount path (required for type=vault). |
| `address` | string | No | Optional Vault server URL (e.g. https://vault.internal:8200). |
<!-- END:SCHEMA_TABLE -->

## `triggers/<name>.yaml`

Defines one Cloudflare trigger entry—either a webhook endpoint (`POST /webhooks/<name>`) or a shared UTC cron schedule. The filename stem becomes `<name>` (`manual` is reserved for built-in GitHub Actions manual dispatch and `triggers/manual.yaml` is rejected):

<!-- BEGIN:SCHEMA_TABLE trigger.schema.json -->
| Key | Type / Values | Required | Description |
| --- | --- | --- | --- |
| `type` | `webhook`, `cron` | Yes | Trigger execution mode managed by Cloudflare Ingress. |
| `enabled` | boolean (default `true`) | No | When false, this trigger is suppressed across Cloudflare ingress, UTC cron ticks, and manifests. |
| `description` | string | No | Optional human-readable summary of this trigger. |
| `cron` | string | If `type=cron` | 5-field UTC cron expression (required when type=cron). |
| `provider` | `generic`, `github` | If `type=webhook` | Webhook payload parser and security preset (required when type=webhook). |
| `auth` | object | If `type=webhook` | Webhook signature/token verification referencing a Cloudflare Worker secret binding (`auth.secretBinding`). |
| `deliveryIdHeader` | string | No | Header used for IngressGuardDO deduplication (generic webhook only; defaults to body SHA-256). |
| `eventHeader` | string | No | HTTP header supplying the short event string (generic webhook only). |
| `eventField` | string | No | Dotted JSON path supplying the short event string (generic webhook only). Pattern: `^[a-zA-Z0-9_]+(\.[a-zA-Z0-9_]+)*$`. |
| `externalIdField` | string | No | Dotted JSON path extracting a bounded reference ID (generic webhook only). Pattern: `^[a-zA-Z0-9_]+(\.[a-zA-Z0-9_]+)*$`. |
| `rateLimitPerHour` | integer (>= 1) | No | Optional hourly IngressGuardDO rate limit override for this webhook trigger. |
<!-- END:SCHEMA_TABLE -->

Remember: `auth.secretBinding` names a secret configured in Cloudflare Worker secrets—never put the secret string in YAML.

## `artifacts/<id>.yaml`

Defines one pluggable external artifact and cross-run state store referenced by `state.artifacts` in `automations/<id>.md`. Only `<provider>://<path>` secret URIs from `secrets/<id>.yaml` are permitted under `auth`—never plaintext tokens, keys, or service-account JSON. Non-YAML files and subdirectories inside `artifacts/` are rejected, store IDs cannot contain `__`, and `cloudflare-artifacts` stores also forbid `__` in `prefix`.

<!-- BEGIN:SCHEMA_TABLE artifact-store.schema.json -->
| Key | Type / Values | Required | Description |
| --- | --- | --- | --- |
| `description` | string | No | Optional human-readable description of this artifact store. |
| `type` | `r2`, `s3`, `gcs`, `git-repo`, `cloudflare-artifacts`, `local` | Yes | Artifact storage backend type (zero plaintext credentials stored in YAML). |
| `accountId` | string | If `type=r2`, `type=cloudflare-artifacts` | Cloudflare account ID (required for type=r2 and type=cloudflare-artifacts). |
| `bucket` | string | If `type=r2`, `type=s3`, `type=gcs` | Object storage bucket name (required for type=r2, type=s3, and type=gcs). |
| `region` | string | If `type=s3` | AWS or S3-compatible region (required for type=s3). |
| `endpoint` | string | No | Optional custom S3-compatible or local-shim HTTP(S) endpoint URL. |
| `forcePathStyle` | boolean (default `false`) | No | Use path-style S3 addressing (useful for MinIO, self-hosted S3, and local shims). |
| `repo` | string | If `type=git-repo` | Dedicated private GitHub repository (`owner/name`) for type=git-repo. Pattern: `^[^/\s]+/[^/\s]+$`. |
| `namespace` | string | If `type=cloudflare-artifacts` | Cloudflare Artifacts namespace (required for type=cloudflare-artifacts). |
| `branch` | string (default `main`) | No | Target Git branch for type=git-repo or type=cloudflare-artifacts. Pattern: `^[a-zA-Z0-9][a-zA-Z0-9._/-]{0,63}$`. |
| `path` | string | If `type=local` | Host directory path outside `workdirRoot` (required for type=local). |
| `prefix` | string (default `state/`) | No | Hard key or directory prefix ceiling scoping every automation/project inside this store. |
| `auth` | object | If `type=r2`, `type=s3`, `type=gcs`, `type=cloudflare-artifacts` | Credential reference configuration reusing `secrets/<id>.yaml` `<provider>://<path>` URIs. |
<!-- END:SCHEMA_TABLE -->

<!-- osf-schema: artifact-store -->
```yaml
# artifacts/r2-state.yaml
description: "Shared R2 bucket for cross-run cursors and build artifacts"
type: r2
accountId: "0123456789abcdef0123456789abcdef"
bucket: "osf-artifacts-prod"
prefix: "state/"
auth:
  type: temp-credentials
  ttl: 15m
  apiTokenRef: "op-app://cloudflare/r2-token-mint"
  parentAccessKeyIdRef: "op-app://cloudflare/r2-parent-access-key-id"
```

## `runtimes/<name>.yaml`

Defines one execution VM. The filename stem becomes `<name>`.

<!-- BEGIN:SCHEMA_TABLE runtime.schema.json -->
| Key | Type / Values | Required | Description |
| --- | --- | --- | --- |
| `description` | string | No | Optional human-readable description of this execution host. |
| `location` | `local`, `remote` | Yes | Whether the runner runs locally (OrbStack/Lima) or on a remote VPS. |
| `os` | `linux`, `macos` | Yes | Target VM operating system. |
| `arch` | `arm64`, `x86_64` | Yes | CPU architecture (`arm64` or `x86_64`). |
| `slots` | integer (>= 1) | Yes | Concurrent execution slots on this runtime host. |
| `isolation` | `vm`, `container`, `dedicated-user` | Yes | OS isolation boundary mode. |
| `runnerLabels` | array of string | Yes | Unique GitHub Actions `runs-on` labels matching this runtime. |
| `harnesses` | object | Yes | Map of harness names (`codex`, `claude-code`, `antigravity`, `muse`, `deepseek`, `opencode`, `gemini`, `aider`, `goose`, `amp`, `cline`, `cursor`, `copilot`, or custom profile keys with `adapter`) to harness settings. |
| `projects` | array of string | Yes | Explicit allowlist of project IDs permitted to execute on this runtime. |
| `ssh` | object | No | Optional SSH/OrbStack/Lima transport coordinates (`{host?, user?, transport?}`). |
<!-- END:SCHEMA_TABLE -->

## `automations/<id>.md`

Consists of YAML frontmatter delimited by `---` followed by the Markdown task prompt.

<!-- BEGIN:SCHEMA_TABLE automation.schema.json -->
| Key | Type / Values | Required | Description |
| --- | --- | --- | --- |
| `enabled` | boolean (default `true`) | No | When false, this automation is omitted from active routes and UTC crons. |
| `project` | string | Yes | Project ID key declared in `factory.yaml`. |
| `runtime` | string | No | Optional runtime filename stem overriding `project.defaultRuntime`. |
| `harness` | string | No | Optional CLI harness name overriding `defaults.harness`. |
| `concurrency` | `queue`, `cancel`, `ignore` | Yes | Per-target concurrency policy. |
| `timeout` | string | No | Optional Go duration override (e.g. `30m`, `1h`). Pattern: `^([0-9]+(\.[0-9]+)?(ms\|s\|m\|h))+$`. |
| `approvalEnvironment` | string | No | GitHub Environment name pausing between `plan` and `execute` for human review (required for generic webhooks unless `trustCloudflareHmac: true`). |
| `trustCloudflareHmac` | boolean (default `false`) | No | Explicit opt-out allowing generic Cloudflare webhooks to execute without approvalEnvironment. |
| `triggers` | array | Yes | Non-empty list of trigger names (`triggers/<name>.yaml` or `manual`) or `{name, event?, label?}` filter objects. |
| `checks` | array | No | Optional deterministic post-agent shell checks run as unprivileged `osf-agent` before pushing. |
| `review` | object | No | Optional read-only cross-harness review pass executed before opening or failing the Draft PR. |
| `retry` | object | No | Optional Cloudflare Ingress work-item retry, exponential cooldown, and circuit-breaker policy. |
| `state` | object | No | Optional cross-run persistent cursor and artifact file state stored on an isolated branch outside `main`. |
<!-- END:SCHEMA_TABLE -->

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

Optional post-agent `checks`, cross-harness `review`, Cloudflare `retry` guardrails, and persistent `state` in `automations/<id>.md`:

<!-- osf-schema: automation -->
```markdown
---
project: my-app
concurrency: queue
triggers:
  - manual
checks:
  - "go test -race ./..."
  - name: vet
    command: "go vet ./..."
    timeout: 5m
    required: true
review:
  harness: claude-code           # Must exist under the target runtime's `harnesses`
  timeout: 5m
  failOnRequestChanges: true
retry:
  maxAttempts: 5
  cooldown: 5m
  circuitBreakerThreshold: 3
state:
  enabled: true
  artifacts: r2-state            # Optional artifacts/<id>.yaml store (defaults to orphan git branch)
  attachMode: sync               # "sync" (download into OSF_ARTIFACTS_IN_DIR) | "presigned-read" (short-lived GET URLs)
  branch: osf-state
  maxBytes: 65536
  persistArtifacts: true
  artifactMaxBytes: 1048576      # Up to 104857600 (100 MiB) when backed by an external store
---
Inspect the cursor in `$OSF_STATE_IN`, perform incremental work, and write updated cursor/artifact references to `$OSF_STATE_OUT`.
```

When `state.enabled: true` is set, the VM broker (`osf-run`) exposes read-only `$OSF_STATE_IN` (`osf-state/0.1` JSON containing `cursor`, `artifacts`, and `data`), writable `$OSF_STATE_OUT`, read-only prior artifacts in `$OSF_ARTIFACTS_IN_DIR` (or short-lived `downloadUrl` entries when `attachMode: presigned-read` is selected on `r2`, `s3`, or `gcs` stores), and writable `$OSF_ARTIFACTS_OUT_DIR` (when `persistArtifacts: true`). The broker validates JSON size, path containment, and scans for secret leaks before saving to the configured `artifacts/<id>.yaml` store, `--state-dir`, or the isolated orphan branch (never `main` or `master`).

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

- **Runner policy** ([runner-policy.schema.json](../schemas/runner-policy.schema.json)): Written by `osf runtime bootstrap` (`0644 root:root`) and enforced by `osf-run` before launching any harness:

<!-- BEGIN:SCHEMA_TABLE runner-policy.schema.json -->
| Key | Type / Values | Required | Description |
| --- | --- | --- | --- |
| `schemaVersion` | `osfs/0.1` | Yes | Spec version matching `factory.yaml`. |
| `runtimeName` | string | Yes | Registered runtime name (`runtimes/<name>.yaml`). |
| `controlRepo` | string | No | Expected private GitHub factory control repo (`owner/name`). Pattern: `^[^/\s]+/[^/\s]+$`. |
| `allowedRepos` | array of string | Yes | Exact target repositories (`owner/name`) permitted on this VM. |
| `allowedActorIds` | array of integer | Yes | Immutable numeric GitHub user IDs allowed to trigger runs. |
| `allowedHarnesses` | object | Yes | Map of harness name to exact allowed binary path or command. |
| `workdirRoot` | string | Yes | Containment root directory for cloned target repositories. |
| `branchPrefix` | string | Yes | Required PR branch prefix enforced on push. |
| `draftPrOnly` | boolean | Yes | Enforce Draft PR creation without merging. |
| `specSha256` | string | No | Expected SHA-256 fingerprint of signed factory spec files for drift detection. Pattern: `^[0-9a-fA-F]{64}$`. |
| `allowedArtifactStores` | object | No | Pinned external artifact stores (`id -> {type, target, prefix}`) permitted on this VM. |
<!-- END:SCHEMA_TABLE -->

- **Compiled manifest** ([manifest.schema.json](../schemas/manifest.schema.json)): Produced by `osf compile` with zero prompts, vaults, URIs, SSH coordinates, or secret values:

<!-- BEGIN:SCHEMA_TABLE manifest.schema.json -->
| Key | Type / Values | Required | Description |
| --- | --- | --- | --- |
| `schemaVersion` | `osfs/0.1` | Yes | Spec version compiled by `osf compile`. |
| `factoryName` | string | Yes | Factory display name from `factory.yaml`. |
| `allowedActorIds` | array of integer | Yes | Numeric GitHub user IDs allowed to initiate webhook dispatches. |
| `webhooks` | array of object | Yes | Enabled webhook ingress sources compiled from triggers/*.yaml (binding names only, zero secrets). |
| `routes` | array of object | Yes | Compiled webhook routing entries matching incoming requests to automations. |
| `cronJobs` | array of object | Yes | Compiled 5-field UTC cron schedule entries dispatched on Worker minute ticks. |
| `automations` | array of object | No | Metadata for all declared automations (enabled, disabled, manual-only). Contains zero prompts or secrets. |
| `specSha256` | string | No | Deterministic SHA-256 fingerprint of signed factory configuration files. Pattern: `^[a-f0-9]{64}$`. |
| `triggers` | array of object | No | All declared triggers from triggers/*.yaml (enabled and disabled; secret binding names only). |
| `runtimes` | array of object | No | Zero-knowledge runtime inventory (excludes SSH hosts, users, and CLI commands). |
| `projects` | array of object | No | Zero-knowledge project inventory (excludes secret names and provider URIs). |
| `inventory` | object | No | Zero-knowledge aggregate counts across secrets, skills, and actors. |
<!-- END:SCHEMA_TABLE -->
