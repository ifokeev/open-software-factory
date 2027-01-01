# Architecture

Open Software Factory separates **ingress routing**, **control-plane orchestration**, and **agent code execution** so no single compromised layer can steal vault credentials or rewrite workflow definitions.

## End-to-End Execution Lifecycle

<p align="center">
  <img src="./assets/webhook-flow.webp" alt="How external triggers reach the agent: 01 EVENT SOURCE User or Tool (GitHub, Sentry, Linear: labels issue autopilot or fires signed HTTP POST) to 02 CLOUDFLARE Trigger Ingress (POST /webhooks/<name>: matches triggers/*.yaml, checks HMAC & logs run, sends ref IDs with no body) to 03 GITHUB ACTIONS Dispatch & Gate (factory-dispatch.yml: runs automation by name, optional human approval, assigns runner to VM) to 04 LINUX VM Verify & Code (Isolated agent runner: fetches issue via API, injects externalId ref, opens reviewable Draft PR)" width="100%" />
</p>

```mermaid
sequenceDiagram
  autonumber
  participant Caller as "External Tool / GitHub"
  participant CF as "Cloudflare Worker + IngressGuardDO"
  participant GA as "GitHub Actions (Control Repo)"
  participant Broker as "VM: osf-broker (osf-run)"
  participant Agent as "VM: osf-agent (codex / claude)"

  Caller->>CF: Webhook POST /webhooks/<source> (HMAC-SHA256 or Bearer)
  CF->>CF: Verify auth, parser preset (github/generic), DO dedupe & rate limit
  CF->>GA: workflow_dispatch (ref pointers only: webhookSource, event, externalId, itemNumber)
  GA->>GA: plan job: osf resolve-dispatch on signed main
  opt approvalEnvironment configured
    GA->>GA: approve job: wait for GitHub Environment reviewer
  end
  GA->>Broker: execute job on self-hosted runner
  Broker->>Broker: Verify commit sig, /etc/osf/runner-policy.yaml & VerifyEvent
  Broker->>GH: Mint 1h single-repo App token & clone into workdirRoot
  Broker->>Broker: Resolve project secrets + stage read-only global skills
  Broker->>Agent: sudo -n -u osf-agent osf-run --agent-exec (scrubbed env)
  Agent-->>Broker: Modify workdir + exit (stream redacted by RedactingWriter)
  Broker-->>Caller: Reject .github/workflows/** & protected branches, push factory/*, open Draft PR
```

> [!NOTE]
> For `triggers/github.yaml` (`type: webhook`, `provider: github`), `osf-run` also calls the GitHub REST API directly (`VerifyEvent`) so even a compromised Cloudflare Worker cannot forge GitHub issue labels or bypass `allowedActorIds`.

## How Triggers & Webhooks Reach Your Coding Agent

Both webhooks and reusable UTC cron schedules live under `triggers/<name>.yaml` and execute inside Cloudflare Ingress. Automations subscribe by trigger name (`triggers: [weekday-morning, manual]` or `{name: github, event: issue_labeled, label: autopilot}`), while `"manual"` stays built-in (`triggers/manual.yaml` is rejected).

### Generic Webhooks (`triggers/sentry.yaml` · `provider: generic`)

External tools (Sentry, Linear, Alertmanager, scripts, CI) declare HMAC-SHA256 or Bearer verification plus optional JSON pointer extraction (`eventField`, `externalIdField`):

1. **`event` filter (for example `event: issue.created`):** If `triggers/sentry.yaml` sets `eventField: action`, Cloudflare extracts the bounded string token (such as `issue.created`) and dispatches only automations whose trigger entry matches that `event` (omit `event` to trigger on every verified delivery).
2. **`externalId` pointer (never raw prose):** `externalIdField: data.issue.id` extracts only a regex-validated ID (`^[a-zA-Z0-9._:/-]{1,128}$`)—stack traces and arbitrary body text are dropped at Cloudflare so untrusted HTTP payloads cannot inject instructions into `workflow_dispatch`.
3. **Agent prompt context & approval gate:** `osf-run` injects `## Verified Webhook Context` (`Source`, `Event`, `External ID`, `Delivery ID`) into the automation prompt and exposes any allowlisted API tokens from `secrets/` so the agent can fetch details safely. Generic webhook automations require `approvalEnvironment` by default (unless you explicitly opt out with `trustCloudflareHmac: true`).

### GitHub Preset (`triggers/github.yaml` · `provider: github`)

Here is what happens end-to-end when you trigger an automation via `issue_labeled`:

1. **You label an issue on GitHub:** You create (or open) an issue in a repo configured in `factory.yaml` and add the label configured on your trigger (for example `autopilot`).
2. **GitHub posts to your Cloudflare trigger:** GitHub sends an HMAC-signed `issues` webhook (`"action": "labeled"`) to `POST /webhooks/github`. Cloudflare verifies the signature against the secret stored in Cloudflare (`triggers/github.yaml` holds only the route, `provider: github`, `event: issue_labeled`, `label: autopilot`, and the `hmacSecretEnv` name), normalizes it to `issue_labeled`, records the event in **Webhook & Cron Logs**, and dispatches GitHub Actions with only reference pointers (`repository`, `issueNumber`, `actorId`).
3. **GitHub Actions dispatches the automation:** `factory-dispatch.yml` finds the automation in `automations/*.md` whose `trigger` matches `github` (plus any approval gate if configured) and routes the job to your self-hosted Linux VM runner.
4. **The Linux VM verifies and codes:** `osf-broker` fetches the real issue title and body directly from the GitHub API using a scoped token, checks your `allowedActorIds` policy, injects those verified details into the configured agent prompt (`codex`, `claude-code`, `antigravity`, `muse`, `deepseek`, `opencode`, `gemini`, or any `custom` harness), and opens a reviewable Draft PR.

GitHub's webhook format splits events across an HTTP header (`X-GitHub-Event`) and a JSON `action` field. Cloudflare normalizes those pairs into four OSF `event` names:

| GitHub `X-GitHub-Event` + JSON `action` | OSF `event` | Extra Checks & VM Enrichment |
| --- | --- | --- |
| `issues` + `"action": "labeled"` | `issue_labeled` | Matches `label`, blocks unallowlisted actors, VM fetches issue title & body via GitHub API |
| `issue_comment` + `"action": "created"` | `issue_comment_created` | Matches comment author against `allowedActorIds`, VM fetches issue context |
| `pull_request_review` + `"action": "submitted"` | `pr_review_submitted` | Blocks external-fork PRs (`head.repo.fork`), verifies review actor via GitHub API |
| `push` | `push` | Verifies pusher ID against `allowedActorIds` |

Delete `triggers/github.yaml` if your factory only triggers from cron, manual runs, or generic Cloudflare webhooks.

## Why GitHub Actions + a Thin Cloudflare Worker?

Instead of maintaining a long-running backend API, database, and web dashboard:

- **GitHub Actions as the control plane** provides signed commit verification on `main`, immutable audit logs, per-project concurrency queues, manual UI/mobile approvals via GitHub Environments, and self-hosted runner registration tied strictly to your private control repository.
- **Cloudflare Workers + SQLite `IngressGuardDO`** provides a globally reachable webhook router (`POST /webhooks/<source>`) and 1-minute UTC cron scheduler (`* * * * *`) without exposing your self-hosted runner VMs to the public internet.
- **Zero-knowledge manifest routing:** Running `osf compile` turns `factory.yaml`, `triggers/*.yaml`, and `automations/*.md` into a secret-free `manifest.json` embedded into the Worker. The Worker forwards only reference pointers (`automationId`, `repo`, `triggerType`, `webhookSource`, `event`, `label`, `externalId`, `actorId`, `itemNumber`, `deliveryId`) and never forwards issue bodies, webhook prose, or credentials.

## Global vs. Repo-Local Skills

<p align="center">
  <img src="./assets/skills-precedence.webp" alt="Three-tier skills precedence: 01 FACTORY GLOBAL my-factory/skills/ (pr-hygiene, conventional-commits, staged read-only 0444/0555) and 02 REPO OVERRIDE target-repo/.agents/ (.agents, .codex, .claude wins on slug match) staged into 03 VM RUNNER SESSION osf-agent ephemeral CODEX_HOME; strictly separated from my-factory/.agents/skills/ (configure-factory and AGENTS.md, local assistant only, never copied to target VMs)" width="100%" />
</p>

Skills follow the `skills/<slug>/SKILL.md` convention defined in `osfs/0.1`:

1. At run start, `osf-broker` inspects the cloned target repository for `.agents/skills/<slug>`, `.codex/skills/<slug>`, `.claude/skills/<slug>`, `.gemini/skills/<slug>`, `.opencode/skills/<slug>`, `.muse/skills/<slug>`, `.deepseek/skills/<slug>`, `.cursor/skills/<slug>`, `.goose/skills/<slug>`, and `.cline/skills/<slug>`.
2. Any global skill from the factory repository's `skills/<slug>` is copied **read-only** (`0444` files, `0555` scripts/directories) into an ephemeral harness skills directory (exposed as `OSF_SKILLS_DIR`, `CODEX_HOME/skills`, or `--add-dir`)—**unless** a skill with the same `<slug>` exists locally in the target repository, in which case the repo-local skill takes precedence and the global copy is skipped.
3. Operator-side authoring skills under `my-factory/.agents/skills/` (such as `configure-factory`) guide your local assistant when editing factory YAML/Markdown specs and are never staged onto target-repo VM runners.
4. For subscription-backed Codex runs, `auth.json` is symlinked from `--agent-auth-dir` (for example `/home/osf-agent/.codex/auth.json`) into the ephemeral `CODEX_HOME`, keeping login credentials available while discarding per-run conversation history and skills on cleanup.
5. For Claude Code runs, `CLAUDE_CONFIG_DIR` points to `--agent-auth-dir` with isolated temporary storage and no write-back of global factory skills.

## Concurrency & Human Approval Gates

Each automation declares one concurrency policy in `automations/<name>.md`:

| Policy | Behavior |
| --- | --- |
| `queue` | Wait behind an active run in the same `osf-<repo>-<automationId>-<itemNumber>` group (`cancel-in-progress: false`). |
| `cancel` | Cancel an in-progress run in the same group (`cancel-in-progress: true`). |
| `ignore` | Ignore duplicate webhook deliveries tracked in `IngressGuardDO`. |

When `approvalEnvironment` is set in an automation's frontmatter, `factory-dispatch.yml` pauses between `plan` and `execute` inside a GitHub Environment gate:

<p align="center">
  <img src="./assets/approval-flow.webp" alt="Human approval gate: JOB 01 PLAN on ubuntu-latest (Runs osf resolve-dispatch, validates signed main spec, checks approvalEnvironment) to JOB 02 APPROVE paused in GitHub Environment (Notifies GitHub UI and Mobile, linked from CF Dashboard, skipped if gate unset) to JOB 03 EXECUTE on Isolated Linux VM (Starts only after approval, resolves scoped secrets, runs codex and claude-code)" width="100%" />
</p>

Because the VM only picks up `execute` after approval, no secrets are resolved and no repository code changes while the run is in `waiting` state. *(On GitHub Free private repos without Environment required reviewers, omit `approvalEnvironment`—setting `trustCloudflareHmac: true` for generic webhooks—and use the Draft PR as your human review gate.)*

## Operational Visibility (CLI + Read-Only Dashboard)

Because every automation dispatches through one workflow (`factory-dispatch.yml`) and cron triggers live in compiled `manifest.json`, Open Software Factory provides two strictly read-only observer views without creating a privileged backend API:

- **`osf status`** summarizes all declared automations, computes the next 24-hour UTC cron schedule locally, queries `factory-dispatch.yml` runs using your existing `gh` credentials, and optionally inspects VM runtime health (`--check-runtimes`).
- **Cloudflare Read-Only Dashboard** (`GET /` and `GET /api/overview` inside `cloudflare-ingress/`, off by default) gates browser and JSON access behind verified Cloudflare Access JWTs (`Cf-Access-Jwt-Assertion`), displaying a zero-knowledge manifest overview (`specSha256`, projects, secret provider types/counts, global skill slugs), trigger readiness (`SECRET BOUND` vs `MISSING SECRET`), live self-hosted runner status (`online`, `busy`, `offline` when `Administration: Read-only` is granted on `GITHUB_DISPATCH_TOKEN`), 24h UTC schedule, recent runs, approval waits, and filterable **Webhook & Cron Logs** (`All`, `Webhooks`, `Cron`, `Rejected`) in `IngressGuardDO` SQLite storage while linking directly to GitHub for approvals and full job logs.

<p align="center">
  <img src="./assets/dashboard-preview.webp" alt="Preview of the Open Software Factory read-only Cloudflare Access dashboard showing zero-knowledge manifest overview, live runtime status, trigger readiness, automations, 24h UTC schedule, recent workflow runs, and Webhook and Cron Logs" width="100%" />
</p>

## Three-Tier Zero-Database State Model

Open Software Factory maintains state across turns, retries, and scheduled sweeps without deploying a separate stateful database server:

1. **Tier 1 — GitHub-Native Resumable Work-Item State (`osf-run` + Git):** Issue/PR and bounded `externalId` dispatches resolve to deterministic `factory/<automation>-<item>` branches via `CloneOrResumeBranch`. Every opened or updated Draft PR embeds a compact machine-readable receipt marker (`<!-- osf-receipt:v1 ... -->`) recording attempt number, head SHA, test checks, and cross-harness review verdict. When `pr_review_submitted` or retry events re-trigger the same item, the VM broker checks out the existing branch, parses the latest marker, injects allowlisted reviewer feedback, and appends follow-up commits.
2. **Tier 2 — Cloudflare `IngressGuardDO` SQLite Operational State:** Each Worker Durable Object tracks deduplicated deliveries, sliding-window rate limits, per-work-item `work_items` counters (`attempts`, `consecutive_failures`, exponential `cooldown_until`, `circuit_open`), and `receipt_summaries`. When `osf-run` is configured with `--receipt-callback-url` and `OSF_RECEIPT_CALLBACK_SECRET`, it posts an HMAC-SHA256 signed non-secret telemetry summary to `POST /callbacks/receipt`; operators can inspect open circuits and reset them through Cloudflare Access (`POST /api/work-items/reset`).
3. **Tier 3 — Cross-Run Automation State (`state:` + pluggable `artifacts/<id>.yaml`):** Opt-in persistent cursors and saved artifact file paths live on an isolated orphan Git branch (`osf-state` by default, never `main`/`master`), a local `--state-dir`, or a declared `artifacts/<id>.yaml` backend (`r2`, `s3`, `gcs`, `git-repo`, `cloudflare-artifacts`, or `local`). At run start, `osf-run` enforces `allowedArtifactStores` from `/etc/osf/runner-policy.yaml`, exchanges scoped short-lived credentials from `secrets/` URIs, mounts prior JSON state read-only at `OSF_STATE_IN`, and either copies prior artifacts into `OSF_ARTIFACTS_IN_DIR` (`attachMode: sync`) or attaches short-lived read-only `downloadUrl` entries (`attachMode: presigned-read` on `r2`, `s3`, and `gcs`). After primary execution, `checks:`, and `review:` succeed, the broker validates `OSF_STATE_OUT` size limits, rejects path traversals or symlinks escaping `OSF_ARTIFACTS_OUT_DIR`, scans for plaintext secret leaks, and commits the updated `osf-state/0.1` envelope. Operators can pre-verify everything locally before deploying with `osf doctor artifacts --local-shim`, `osf doctor ingress` (dispatch-matrix simulation), and `osf-run --dry-run --probe-state`.
