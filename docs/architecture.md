# Architecture

Open Software Factory separates **ingress routing**, **control-plane orchestration**, and **agent code execution** so no single compromised layer can steal vault credentials or rewrite workflow definitions.

## End-to-End Execution Lifecycle

```mermaid
sequenceDiagram
  autonumber
  participant GH as "GitHub (Target Repo)"
  participant CF as "Cloudflare Worker + IngressGuardDO"
  participant GA as "GitHub Actions (Control Repo)"
  participant Broker as "VM: osf-broker (osf-run)"
  participant Agent as "VM: osf-agent (codex / claude)"

  GH->>CF: Webhook POST /webhooks/github (HMAC-SHA256)
  CF->>CF: Check signature, actorId, fork flag, routes, DO rate limit
  CF->>GA: workflow_dispatch (ref pointers only: repo, actorId, itemNumber)
  GA->>GA: plan job: osf resolve-dispatch on signed main
  opt approvalEnvironment configured
    GA->>GA: approve job: wait for GitHub Environment reviewer
  end
  GA->>Broker: execute job on self-hosted runner
  Broker->>Broker: Verify commit sig, /etc/osf/runner-policy.yaml & GitHub API event
  Broker->>GH: Mint 1h single-repo App token & clone into workdirRoot
  Broker->>Broker: Resolve project secrets + stage read-only global skills
  Broker->>Agent: sudo -n -u osf-agent osf-run --agent-exec (scrubbed env)
  Agent-->>Broker: Modify workdir + exit (stream redacted by RedactingWriter)
  Broker->>GH: Reject .github/workflows/** & protected branches, push factory/*, open Draft PR
```

## Why GitHub Actions + a Thin Cloudflare Worker?

Instead of maintaining a long-running backend API, database, and web dashboard:

- **GitHub Actions as the control plane** provides signed commit verification on `main`, immutable audit logs, per-project concurrency queues, manual UI/mobile approvals via GitHub Environments, and self-hosted runner registration tied strictly to your private control repository.
- **Cloudflare Workers + SQLite `IngressGuardDO`** provides a globally reachable webhook receiver (`POST /webhooks/github`) and 1-minute UTC cron scheduler (`* * * * *`) without exposing your self-hosted runner VMs to the public internet.
- **Zero-knowledge manifest routing:** Running `osf compile` turns `factory.yaml` and `automations/*.md` into a secret-free `manifest.json` embedded into the Worker. The Worker forwards only reference pointers (`automationId`, `repo`, `triggerType`, `event`, `label`, `actorId`, `itemNumber`, `deliveryId`) and never forwards issue bodies, comments, or credentials.

## Global vs. Repo-Local Skills

Skills follow the `skills/<slug>/SKILL.md` convention defined in `osfs/0.1`:

1. At run start, `osf-broker` inspects the cloned target repository for `.agents/skills/<slug>`, `.codex/skills/<slug>`, and `.claude/skills/<slug>`.
2. Any global skill from the factory repository's `skills/<slug>` is copied **read-only** (`0444` files, `0555` scripts/directories) into an ephemeral `CODEX_HOME/skills/` directory—**unless** a skill with the same `<slug>` exists locally in the target repository, in which case the repo-local skill takes precedence and the global copy is skipped.
3. For subscription-backed Codex runs, `auth.json` is symlinked from `--agent-auth-dir` (for example `/home/osf-agent/.codex/auth.json`) into the ephemeral `CODEX_HOME`, keeping login credentials available while discarding per-run conversation history and skills on cleanup.
4. For Claude Code runs, `CLAUDE_CONFIG_DIR` points to `--agent-auth-dir` with isolated temporary storage and no write-back of global factory skills.

## Concurrency & Human Approval Gates

Each automation declares one concurrency policy in `automations/<name>.md`:

| Policy | Behavior |
| --- | --- |
| `queue` | Wait behind an active run in the same `osf-<repo>-<automationId>-<itemNumber>` group (`cancel-in-progress: false`). |
| `cancel` | Cancel an in-progress run in the same group (`cancel-in-progress: true`). |
| `ignore` | Ignore duplicate webhook deliveries tracked in `IngressGuardDO`. |

When `approvalEnvironment` is set in an automation's frontmatter, `factory-dispatch.yml` runs the lightweight `plan` job (`osf resolve-dispatch`), pauses at the `approve` job until a reviewer approves in the GitHub UI or GitHub Mobile, and only then dispatches the `execute` job to the self-hosted VM runner.

## Operational Visibility (CLI + Read-Only Dashboard)

Because every automation dispatches through one workflow (`factory-dispatch.yml`) and cron triggers live in compiled `manifest.json`, Open Software Factory provides two strictly read-only observer views without creating a privileged backend API:

- **`osf status`** summarizes all declared automations, computes the next 24-hour UTC cron schedule locally, queries `factory-dispatch.yml` runs using your existing `gh` credentials, and optionally inspects VM runtime health (`--check-runtimes`).
- **Cloudflare Read-Only Dashboard** (`GET /` and `GET /api/overview` inside `cloudflare-ingress/`, off by default) gates browser and JSON access behind verified Cloudflare Access JWTs (`Cf-Access-Jwt-Assertion`), displaying automation state, 24h UTC schedule, recent runs, approval waits, and `IngressGuardDO` activity while linking directly to GitHub for approvals and logs.
