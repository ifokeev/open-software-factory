# CLI Reference

Open Software Factory ships two static Go binaries (`CGO_ENABLED=0`): `osf` for operators and CI workflows, and `osf-run` for the VM broker and privilege-dropped child execution. See [Installation](../README.md#installation) for release downloads and `go install`.

## `osf`

```text
osf <subcommand> [arguments] [flags]
```

### `osf init`

Scaffold a starter `osfs/0.1` factory repository (`AGENTS.md`, `.agents/skills/configure-factory/SKILL.md`, `factory.yaml`, `secrets/`, `triggers/`, `runtimes/local.yaml`, `automations/fix-issue.md`, `skills/` including `pr-hygiene` and `conventional-commits`, `.gitignore`, and `.github/workflows/`).

When the `gh` CLI is installed and authenticated, `osf init` automatically populates `github.allowedActorIds` in `factory.yaml` with your permanent numeric GitHub user ID (`- <id> # <username>`), falling back to placeholder `12345` when offline or unauthenticated.

```bash
osf init [dir] [--force] [--no-gh-detect]
```

| Flag / Arg | Default | Description |
| --- | --- | --- |
| `[dir]` | `.` | Positional target directory |
| `--dir` | `""` | Optional named alternative to positional `[dir]` |
| `--force` | `false` | Overwrite existing files in a non-empty directory |
| `--no-gh-detect` | `false` | Skip auto-detecting `github.allowedActorIds` via `gh` CLI |

### `osf validate`

Validate `factory.yaml`, `runtimes/*.yaml`, `automations/*.md`, and `skills/*/SKILL.md` against the `osfs/0.1` JSON Schemas and cross-file constraints.

```bash
osf validate [dir]
```

### `osf compile`

Compile enabled triggers from `factory.yaml` and `automations/*.md` into a deterministic, secret-free `manifest.json` for `cloudflare-ingress/`.

```bash
osf compile [dir] [--out manifest.json]
```

| Flag / Arg | Default | Description |
| --- | --- | --- |
| `[dir]` | `.` | Factory repository root |
| `--out` | `-` | Output file path (`-` writes to stdout) |

### `osf status`

Display a read-only operational overview of declared automations, upcoming UTC cron schedules, recent `factory-dispatch.yml` workflow runs (including last run per automation and approval waits), and optional live VM runner health.

```bash
osf status [dir] [flags]
```

| Flag | Default | Description |
| --- | --- | --- |
| `--factory-dir` | `.` | Path to factory repository root |
| `--control-repo` | *(auto)* | Control GitHub repository (`owner/name`, auto-detected from `git remote get-url origin` when omitted) |
| `--window` | `"24h"` | Upcoming UTC cron lookahead window (Go duration, e.g. `24h`, `48h`) |
| `--limit` | `15` | Maximum recent GitHub Actions workflow runs to fetch |
| `--check-runtimes` | `false` | Query registered VMs via `osf runtime status` for policy SHA-256 sync, runner service, and harness auth |

### `osf harnesses`

List all 13 built-in coding agent harness adapters plus `custom`, including default executables, aliases, and supported auth modes.

```bash
osf harnesses [--json]
```

| Flag | Default | Description |
| --- | --- | --- |
| `--json` | `false` | Emit harness catalog as JSON |
| `--github-api-url` | `"https://api.github.com"` | GitHub REST API base URL |
| `--no-github` | `false` | Skip GitHub Actions API queries (show local inventory + UTC schedule only) |
| `--json` | `false` | Emit machine-readable JSON status report |

### `osf resolve-dispatch`

Validate `workflow_dispatch` inputs against `factory.yaml`, verify actor and project/runtime bindings, and print a JSON execution plan (optionally writing step outputs for GitHub Actions).

```bash
osf resolve-dispatch [flags]
```

| Flag | Default | Description |
| --- | --- | --- |
| `--factory-dir` | `.` | Path to factory repository root |
| `--automation` | `""` | Automation ID (`automations/<id>.md`) |
| `--repo` | `""` | Target repository (`owner/name`) |
| `--trigger-type` | `"manual"` | Trigger source: `manual`, `webhook`, or `cron` |
| `--webhook-source` | `""` | Trigger filename stem under `triggers/<source>.yaml` when `--trigger-type=webhook` |
| `--event` | `""` | Webhook event name when `--trigger-type=webhook` |
| `--label` | `""` | Optional label name when `--trigger-type=webhook` (`provider: github`) |
| `--external-id` | `""` | Optional bounded external reference ID when `--trigger-type=webhook` |
| `--actor-id` | `0` | Numeric GitHub user ID |
| `--item-number` | `0` | Optional GitHub issue or PR number |
| `--runtime` | `""` | Optional runtime override |
| `--github-output` | `""` | Optional `$GITHUB_OUTPUT` file path to append workflow outputs |

### `osf runtime bootstrap`

Commission an isolated Linux VM runtime: write host-immutable `/etc/osf/runner-policy.yaml` (`0644 root:root`), optionally stream `OP_SERVICE_ACCOUNT_TOKEN` to `/etc/osf/env` (`0600 osf-broker:osf-broker`), register `actions/runner`, verify configured harness binaries and non-interactive auth checks, and run isolation preflight checks.

```bash
osf runtime bootstrap <runtime-name> [flags]
```

| Flag | Default | Description |
| --- | --- | --- |
| `--factory-dir` | `.` | Path to factory repository root |
| `--control-repo` | `""` | Control GitHub repository (`owner/name`) |
| `--host` | `""` | Explicit SSH host or IP override |
| `--tf-dir` | `""` | Terraform/OpenTofu directory for reading `ssh_host` output |
| `--workdir-root` | `"/var/lib/osf/work"` | Host workdir root enforced by `runner-policy.yaml` |
| `--op-token-env` | `""` | Host env var containing per-runtime `OP_SERVICE_ACCOUNT_TOKEN` |
| `--runner-token-env` | `""` | Host env var containing one-time GitHub runner registration token |
| `--skip-harness-auth` | `false` | Skip non-interactive harness auth checks (`--skip-codex-login` accepted as an alias) |
| `--reauth` | `false` | Run supported non-interactive re-authentication command under `osf-agent` |
| `--dry-run` | `false` | Print bootstrap steps and `specSha256` without modifying the VM |

### `osf runtime status`

Check `/etc/osf/runner-policy.yaml` `specSha256` drift against the local Git tree, `osf-runner.service` state, and configured harness auth checks.

```bash
osf runtime status <runtime-name> [--factory-dir .] [--host <host>] [--tf-dir <dir>]
```

### `osf runtime revoke`

Deregister `actions/runner`, stop `osf-runner.service`, and wipe `/etc/osf/env` and `/etc/osf/runner-policy.yaml` on the VM.

```bash
osf runtime revoke <runtime-name> [--factory-dir .] [--host <host>] [--tf-dir <dir>] [--dry-run]
```

### `osf version`

Print CLI and supported specification version (`osfs/0.1`).

```bash
osf version
```

## `osf-run`

Runtime broker invoked by GitHub Actions workflows on the VM (`osf-broker`), plus internal privilege-drop entrypoint (`--agent-exec`).

### Broker mode

```bash
osf-run --automation <id> --repo <owner/name> --actor-id <id> [flags]
```

| Flag | Default | Description |
| --- | --- | --- |
| `--factory-dir` | `.` | Path to factory repository root |
| `--automation` | *(required)* | Automation ID from `automations/<id>.md` |
| `--repo` | *(required)* | Target repository (`owner/name`) |
| `--actor-id` | *(required)* | Positive numeric GitHub actor ID |
| `--issue` | `0` | Optional GitHub issue or PR number |
| `--trigger-type` | `"manual"` | Trigger source: `manual`, `webhook`, or `cron` |
| `--webhook-source` | `""` | Trigger filename stem under `triggers/<source>.yaml` when `--trigger-type=webhook` |
| `--event` | `""` | Webhook event name when `--trigger-type=webhook` |
| `--label` | `""` | Optional label filter when `--trigger-type=webhook` (`provider: github`) |
| `--external-id` | `""` | Optional bounded external reference ID when `--trigger-type=webhook` |
| `--delivery-id` | `""` | Optional webhook/dispatch correlation ID |
| `--workdir` | `""` | Target working directory (auto-cloned inside `workdirRoot` when `--clone-and-pr` is set) |
| `--policy-file` | `""` | Path to `runner-policy.yaml` (auto-loads `/etc/osf/runner-policy.yaml` when present) |
| `--agent-user` | `""` | Unprivileged OS user to drop privileges to (e.g. `osf-agent`) |
| `--agent-auth-dir` | `""` | Persistent isolated auth directory (for example `/home/osf-agent/.codex`) |
| `--prompt-file` | `""` | Optional file appending verified event context to the automation prompt |
| `--github-api-url` | `"https://api.github.com"` | GitHub REST API base URL |
| `--github-git-url` | `"https://github.com"` | GitHub Git base URL |
| `--clone-and-pr` | `false` | Mint 1h single-repo App token, re-verify event via GitHub API, clone repo, push `factory/*`, and open Draft PR |
| `--verify-commit-sig` | `false` | Verify Git commit signature on `--factory-dir` `HEAD` before running |
| `--allowed-signers-file` | `""` | Optional SSH `allowedSignersFile` for `git verify-commit` |
| `--step-summary-file` | `$GITHUB_STEP_SUMMARY` | Path to write Markdown run summary |
| `--dry-run` | `false` | Validate spec and policy and print execution plan without launching the coding CLI |
| `--version` | `false` | Print `osf-run` and spec version |

### Privilege-drop mode (`--agent-exec`)

Invoked internally by the broker via `sudo -n -u osf-agent /usr/local/bin/osf-run --agent-exec --env-file <path> -- <cmd> [args...]`:

1. Reads and immediately unlinks the ephemeral JSON environment file.
2. Runs a second pass of `ScrubMasterEnv` to guarantee zero master vault or GitHub App credentials remain.
3. Replaces itself directly with the target CLI binary via `syscall.Exec`.
