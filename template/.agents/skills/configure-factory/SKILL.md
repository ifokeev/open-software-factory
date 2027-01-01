---
name: configure-factory
description: Author, edit, and validate Open Software Factory (osfs/0.1) YAML and Markdown configurations including factory.yaml, secrets/, triggers/, artifacts/, runtimes/, automations/, and skills/.
---

# Configure Open Software Factory (`osfs/0.1`)

Use this skill whenever the operator asks you to create, modify, or debug configuration files in this factory control repository (`factory.yaml`, `secrets/`, `triggers/`, `artifacts/`, `runtimes/`, `automations/`, or `skills/`).

## Scope & Isolation Rule

- **`.agents/skills/` (here)** guides **you**, the operator's local assistant editing this factory control repo.
- **`skills/<slug>/SKILL.md`** holds **global skills** staged read-only (`0444`) into **target application repositories** (e.g., `my-app`) when the autonomous VM runner executes tasks.
- Never place factory admin configuration skills inside `skills/`, and **never commit plaintext secrets, `.env` files, private keys, or credentials** anywhere in Git.
- All structured YAML documents reject unknown keys (`additionalProperties: false`); only keys prefixed with `x-` are allowed as custom extensions.

---

## 1. `factory.yaml` (Root Spec)

Required top-level keys: `schemaVersion`, `name`, `github`, `projects`, `defaults`. Optional: `mesh`.

<!-- osf-schema: factory -->
```yaml
schemaVersion: "osfs/0.1"
name: my-factory

github:
  appId: "123456"                             # Your own private GitHub App ID (optional for local --dry-run)
  appPrivateKeyRef: "op-app://github/pem"     # Secret URI for your GitHub App PEM key (optional for --dry-run)
  allowedActorIds:                            # Numeric GitHub user IDs (`gh api user --jq .id`; immutable vs usernames)
    - 12345678 # your-github-username
  branchPrefix: "factory/"                    # Default: factory/
  draftPrOnly: true                           # Always keep true unless user explicitly disables

projects:
  my-app:                                     # Key pattern: ^[a-zA-Z0-9][a-zA-Z0-9_-]*$
    repo: "myorg/my-app"                      # Exact owner/name
    defaultRuntime: "local"                   # Matches runtimes/<name>.yaml stem
    secrets:                                  # Env var names: ^[A-Z_][A-Z0-9_]*$
      NPM_TOKEN: "op-app://npm/token"         # Shorthand (defaults to inject: env)
      SIGNING_KEY:                            # Object form for ephemeral file injection
        ref: "sops-prod://keys/signing"
        inject: file                          # Written 0600, shredded on exit

defaults:
  harness: "codex"
  timeout: "30m"                              # Go duration string: ([0-9]+(\.[0-9]+)?(ms|s|m|h))+
  maxConcurrentRuns: 2                        # Integer >= 1

mesh:                                         # Optional
  controlUrl: ""                              # "" for Tailscale Free, HTTPS URL for Headscale
  operatorGroup: "group:operators"
```

---

## 2. `secrets/<id>.yaml` & `secrets/*.enc.yaml`

Each `secrets/<id>.yaml` file defines one scoped secret provider referenced by `<id>://<path>` in `factory.yaml`. No `..` path traversal segments are allowed.

| `type` | Required fields | Optional fields | Reference path resolution |
| --- | --- | --- | --- |
| `1password` | `vault` | — | `op://<vault>/<path>` via `op read --no-newline` |
| `sops` | `file` | — | `sops -d --extract '["seg1"]["seg2"]' <file>` |
| `os-keychain` | `servicePrefix` | — | `service=<servicePrefix>-<firstSeg>`, `account=<secondSeg or default>` |
| `env` | `prefix` | — | Host env `<prefix>` + uppercased `<path>` (`/` `.` `-` → `_`) |
| `aws-secrets-manager` | `region`, `prefix` | — | `--region <region> --secret-id "<prefix><path>"` |
| `bitwarden` | `projectId` | — | `bws secret list <projectId>` matching `key == <path>` |
| `vault` | `mount`, `prefix` | `address` | `vault kv get -mount=<mount> -field=<field> <prefix>/<path>` (use `#<field>`, default `value`) |
| `gcp-secret-manager` | `projectId`, `prefix` | — | `gcloud secrets versions access latest --project=<projectId> --secret="<prefix><path-with-dashes>"` |

### Strict Secret Rules

- Every `secrets/<id>.yaml` allows only `type`, optional `description`, and that provider's fields (`additionalProperties: false`, `x-*` allowed).
- `osf validate` rejects `.env`, `.key`, `.pem`, `.json`, and plaintext secret files anywhere in `secrets/` or `triggers/`.
- Every `secrets/*.enc.yaml` file **must** contain a top-level `sops:` metadata block and have every leaf value encrypted (`ENC[...]`).
- Host master credentials (`OP_SERVICE_ACCOUNT_TOKEN`, `SOPS_AGE_KEY_FILE`, `BWS_ACCESS_TOKEN`, `VAULT_TOKEN`, AWS/GCP creds) belong **only** in `/etc/osf/env` (`0600 osf-broker`) on the Linux VM — never in `factory.yaml` or Cloudflare.

---

## 3. `triggers/<name>.yaml`

Defines one Cloudflare trigger entry. The filename stem becomes `<name>`. The name `manual` is reserved (`triggers/manual.yaml` is rejected).

### Webhook trigger (`type: webhook`)

Forbids `cron`. Requires `provider` (`github` or `generic`) and `auth`:

<!-- osf-schema: trigger -->
```yaml
# triggers/sentry.yaml
type: webhook
enabled: true                                 # Default: true
description: "Inbound Sentry issue alerts"
provider: generic                             # "github" | "generic"
auth:
  type: hmac-sha256                           # Required for generic: "hmac-sha256" | "bearer"
  secretBinding: WEBHOOK_SECRET_SENTRY        # Matches ^[A-Z][A-Z0-9_]*$ (Cloudflare secret name)
  signatureHeader: Sentry-Hook-Signature      # Required when generic + hmac-sha256
  signaturePrefix: ""                         # Optional prefix before hex digest (e.g. "sha256=")
  # authHeader: Authorization                 # Optional header for bearer auth (default: Authorization)
deliveryIdHeader: Request-ID                  # Optional (generic only; defaults to body SHA-256)
eventHeader: Sentry-Hook-Resource             # Optional (generic only)
eventField: action                            # Optional dotted JSON path (generic only)
externalIdField: data.issue.id                # Optional bounded ref ID (generic only)
rateLimitPerHour: 60                          # Optional hourly IngressGuardDO cap
```

For GitHub webhooks (`provider: github`), set `auth.type: hmac-sha256` (or omit to default to `hmac-sha256`) and omit generic-only fields (`deliveryIdHeader`, `eventHeader`, `eventField`, `externalIdField`).

### Cron trigger (`type: cron`)

Forbids `provider`, `auth`, `deliveryIdHeader`, `eventHeader`, `eventField`, `externalIdField`, and `rateLimitPerHour`:

<!-- osf-schema: trigger -->
```yaml
# triggers/weekday-morning.yaml
type: cron
enabled: true
description: "Weekday morning sweep at 06:00 UTC"
cron: "0 6 * * 1-5"                           # Exact 5-field UTC cron expression
```

Remember: `auth.secretBinding` names a secret configured in Cloudflare Worker secrets—never put the secret string in YAML.

---

## 4. `artifacts/<id>.yaml` (Pluggable Artifact & State Stores)

Defines optional external storage backends for cross-run cursors and artifacts referenced by `state.artifacts` in `automations/<id>.md`. Top-level keys: `type` (required: `r2`, `s3`, `gcs`, `git-repo`, `cloudflare-artifacts`, `local`), `description`, `accountId`, `bucket`, `region`, `endpoint`, `forcePathStyle`, `repo`, `namespace`, `branch`, `path`, `prefix`, and `auth`.

- Reuse `secrets/<id>.yaml` `<provider>://<path>` URIs inside `auth` (`apiTokenRef`, `parentAccessKeyIdRef`, `accessKeyIdRef`, `secretAccessKeyRef`, `serviceAccountKeyRef`, `tokenRef`, `appPrivateKeyRef`). Never store plaintext credentials in `artifacts/*.yaml`.
- Store IDs cannot contain `__` (and `cloudflare-artifacts` stores also forbid `__` in `prefix`), and `artifacts/` rejects subdirectories or non-YAML files.
- `attachMode: presigned-read` is supported on `r2`, `s3`, and `gcs` only (rejected on `git-repo`, `cloudflare-artifacts`, and `local`).

<!-- osf-schema: artifact-store -->
```yaml
# artifacts/r2-state.yaml
description: "Scoped R2 bucket for cross-run cursors and artifacts"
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

---

## 5. `runtimes/<name>.yaml`

Defines a local or remote execution host. Built-in harness keys include `codex`, `claude-code`, `antigravity` (`agy`), `muse`, `deepseek` (`dsh`), `opencode`, `gemini`, `aider`, `goose`, `amp`, `cline`, `cursor`, `copilot`, or any custom profile name paired with `adapter:` (use `adapter: custom` + `args` + optional `promptMode` for arbitrary CLIs). Required keys: `location`, `os`, `arch`, `slots`, `isolation`, `runnerLabels`, `harnesses`, `projects`.

<!-- osf-schema: runtime -->
```yaml
description: "Primary Linux runner VM"        # Optional
location: local                               # "local" | "remote"
os: linux                                     # "linux" | "macos"
arch: arm64                                   # "arm64" | "x86_64"
slots: 2                                      # Integer >= 1
isolation: vm                                 # "vm" | "container" | "dedicated-user"
runnerLabels: ["self-hosted", "linux", "arm64", "osf-local"]
harnesses:
  codex:
    command: "codex"
    authMode: subscription                    # "subscription" | "api-key"
    sandboxMode: workspace-write              # "read-only" | "workspace-write" | "danger-full-access"
    # model: "o3"                             # Optional
    # adapter: "codex"                        # Optional override; built-in or "custom"
    # args: []                                # Extra args or argv template for "custom"
    # promptMode: stdin                       # "stdin" | "arg" (only when adapter is "custom")
projects: ["my-app"]                          # Explicit allowlist of project IDs
ssh:                                          # Optional
  host: "osf-vm"
  user: "osf-admin"
  transport: auto                             # "auto" | "ssh" | "orb" | "lima"
```

---

## 6. `automations/<id>.md`

YAML frontmatter (`enabled?`, `project`, `runtime?`, `harness?`, `concurrency`, `timeout?`, `approvalEnvironment?`, `trustCloudflareHmac?`, `triggers`, `checks?`, `review?`, `retry?`, `state?`) followed by the Markdown task prompt.

<!-- osf-schema: automation -->
```markdown
---
enabled: true
project: my-app
runtime: local                                # Optional; defaults to project.defaultRuntime
harness: codex                                # Optional; defaults to defaults.harness
concurrency: queue                            # "queue" | "cancel" | "ignore"
timeout: 30m                                  # Optional; defaults to defaults.timeout
approvalEnvironment: production-approval      # Required for generic webhooks unless trustCloudflareHmac: true
# trustCloudflareHmac: false
triggers:
  - name: github
    event: issue_labeled                      # GitHub events: issue_labeled, issue_comment_created, pr_review_submitted, push
    label: "autopilot"                        # Optional label filter (GitHub webhooks only)
  - weekday-morning                           # Shorthand for triggers/weekday-morning.yaml or unfiltered webhooks
  - manual                                    # Built-in GitHub Actions workflow_dispatch
checks:                                       # Optional post-agent shell checks run as unprivileged osf-agent
  - "go test ./..."
  # - name: lint
  #   command: "make lint"
  #   timeout: 5m
  #   required: true
review:                                       # Optional read-only cross-harness review pass before Draft PR
  harness: claude-code
  timeout: 5m
  failOnRequestChanges: false
retry:                                        # Optional Cloudflare Ingress work-item retry & circuit breaker policy
  maxAttempts: 5
  cooldown: 5m
  circuitBreakerThreshold: 3
state:                                        # Optional cross-run cursor and artifact file state (isolated branch or artifacts/<id>.yaml)
  enabled: false
  # artifacts: r2-state                         # Optional artifacts/<id>.yaml store ID
  # attachMode: sync                            # "sync" | "presigned-read" (r2/s3/gcs only)
  branch: osf-state
  maxBytes: 65536
  persistArtifacts: false
  artifactMaxBytes: 1048576                     # Up to 104857600 (100 MiB) on external stores
---
Investigate the requested task and open a reviewable draft PR on `factory/*`.
```

Cross-file invariants enforced by `osf validate`:
- `project` must exist in `factory.yaml` and appear in the chosen runtime's `projects` allowlist.
- Generic webhook triggers require `approvalEnvironment` unless `trustCloudflareHmac: true` is explicitly set.
- `cron` and `manual` triggers forbid `event` and `label`.

---

## 7. `skills/<slug>/SKILL.md`

Target-repo global skill bundle:
- Directory slug `<slug>` **must** equal frontmatter `name`.
- Both frontmatter `name` and `description` plus the Markdown body must be non-empty.
- Repo-local `.agents/skills/<slug>` (or `.codex/skills/`, `.claude/skills/`, `.gemini/skills/`, `.opencode/skills/`, `.muse/skills/`, `.deepseek/skills/`, `.cursor/skills/`, `.goose/skills/`, `.cline/skills/`) in the target repo wins automatically on slug collision.

---

## 8. Mandatory Verification & Operator Follow-up Checklist

After **every** edit to factory configuration:

1. Validate schemas, check for leaked plaintext secrets, simulate the dispatch matrix, test the zero-cloud SigV4 artifact shim, and compile the manifest:
   ```bash
   osf validate .
   osf doctor . --local-shim
   osf compile . --out manifest.json
   ```
2. *(Optional)* Probe external artifact store read credentials or dry-run a broker plan locally:
   ```bash
   osf doctor artifacts --probe .
   osf-run --factory-dir . --automation <id> --repo <owner/name> --actor-id <id> --dry-run --probe-state
   ```
3. Explicitly notify the user if follow-up operational steps are needed:
   - Added/changed `secrets/` or `artifacts/` host credentials → set the token or `SOPS_AGE_KEY_FILE` in `/etc/osf/env` (`0600`) on the VM.
   - Changed `factory.yaml` (`projects`, `allowedActorIds`, `secrets`, `triggers/`, `artifacts/`, `runtimes/`, `automations/`, `skills/`) → re-run `osf runtime bootstrap <runtime>` to update `/etc/osf/runner-policy.yaml` if host policy changed.
   - Added a new webhook `auth.secretBinding` → set that secret on Cloudflare Workers (`cf secret put` / Cloudflare dashboard) and redeploy `deploy-ingress.yml`.
