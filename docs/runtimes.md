# Runtimes & VM Provisioning

Commission isolated Ubuntu 24.04 LTS worker VMs locally on macOS (OrbStack or Lima) or on remote cloud hosts (Hetzner / Terraform), then manage policy sync and credentials with `osf runtime`.

<p align="center">
  <img src="./assets/vm-isolation.webp" alt="Isolated Ubuntu 24.04 VM three-user boundary: 01 BOOTSTRAP ONLY osf-admin (writes /etc/osf/runner-policy.yaml, streams /etc/osf/env 0600, never executes agent jobs) to 02 PRIVILEGED BROKER osf-broker (reads /etc/osf/env and secrets, mints 1h single-repo App token, scrubs OP_*, SOPS_*, AWS_*, GH_*) to 03 UNTRUSTED SANDBOX osf-agent (nologin, /var/lib/osf/work, runs codex / claude-code CLI, zero access to /etc/osf/env, RedactingWriter scrubs all logs)" width="100%" />
</p>

## Prerequisites

- `osf` and `osf-run` binaries installed locally ([Installation](../README.md#installation), or `make build-all` for cross-compiled Linux binaries)
- Your initialized factory repository (for example `./my-factory`)
- A dedicated 1Password Service Account token (or credentials for your configured [secret provider](./spec-reference.md#secret-providers))
- A GitHub Actions self-hosted runner registration token scoped to your private control repository

## Choosing a Runtime Type

| Option | Best for | Network exposure | Where to start |
| --- | --- | --- | --- |
| **Local VM (OrbStack / Lima)** | Single-developer workstations, fast iteration on macOS | Private local VM bridge; outbound HTTPS only | [infra/terraform/examples/local-vm](../infra/terraform/examples/local-vm/README.md) |
| **Remote VPS (Hetzner / Terraform)** | Always-on cron automations and shared team capacity | Zero public inbound ports; SSH over WireGuard mesh | [infra/terraform/examples/hetzner](../infra/terraform/examples/hetzner/README.md) |

## Option A: Local Linux VM (OrbStack or Lima)

> [!WARNING]
> Never mount your macOS `$HOME`, `~/.ssh`, or login Keychain into an agent VM. Always keep `mounts: []` in Lima or create a clean isolated OrbStack machine.

### Using OrbStack

```bash
orb create ubuntu:24.04 local
orb -m local sudo bash -c '
  id osf-admin >/dev/null 2>&1 || useradd -m -s /bin/bash -G sudo osf-admin
  id osf-broker >/dev/null 2>&1 || useradd -m -s /usr/sbin/nologin osf-broker
  id osf-agent >/dev/null 2>&1 || useradd -m -s /usr/sbin/nologin osf-agent
  echo "osf-broker ALL=(osf-agent:osf-agent) NOPASSWD: /usr/local/bin/osf-run --agent-exec *" > /etc/sudoers.d/osf-broker
  chmod 0440 /etc/sudoers.d/osf-broker
  install -d -m 0755 -o root -g root /etc/osf
  install -d -m 0775 -o osf-broker -g osf-agent /var/lib/osf/work
  install -d -m 0700 -o osf-agent -g osf-agent /home/osf-agent/.codex
'

# Install Linux osf-run & osf inside the VM from GitHub Releases:
orb -m local bash -c 'curl -fsSL https://raw.githubusercontent.com/ifokeev/open-software-factory/main/scripts/install.sh | OSF_INSTALL_DIR=/usr/local/bin sudo -E sh'

# Or copy locally cross-compiled binaries (`make build-all`) into the VM:
# orb -m local sudo install -m 0755 ./bin/osf-run-linux-arm64 /usr/local/bin/osf-run
# orb -m local sudo install -m 0755 ./bin/osf-linux-arm64 /usr/local/bin/osf
```

### Using Lima

```bash
limactl start --name=local infra/terraform/examples/local-vm/lima.yaml.example
```

Ensure `git`, the GitHub `actions/runner` tarball under `/opt/actions-runner`, and whichever coding CLI binaries you declare in `runtimes/<name>.yaml` (`codex`, `claude`, `agy`, `muse`, `dsh`, `opencode`, etc. — see [Coding Agent Harnesses](./harnesses.md)) are installed on the VM before commissioning.

## Option B: Remote VPS (Terraform / OpenTofu)

The `infra/terraform/modules/osf-linux-vm` module provisions Ubuntu 24.04 LTS with:

- Three-user separation (`osf-admin`, `osf-broker`, `osf-agent`) and restricted `sudoers`
- Deny-all inbound UFW rules (when `allow_public_ssh = false`)
- Optional Tailscale or Headscale overlay join via a 10-minute single-use `TF_VAR_mesh_preauth_key`
- Zero persistent vault or GitHub App secrets in `cloud-init`

```bash
cd infra/terraform/examples/hetzner
export HCLOUD_TOKEN="..."
export TF_VAR_operator_ssh_public_key="$(cat ~/.ssh/id_ed25519.pub)"
export TF_VAR_mesh_preauth_key="<single-use-10m-tag-locked-key>"

terraform init
terraform apply
```

## Commissioning with `osf runtime bootstrap`

Run `osf runtime bootstrap` from your workstation to compile `/etc/osf/runner-policy.yaml`, stream your per-runtime 1Password token into `/etc/osf/env` (`0600 osf-broker:osf-broker`), register the ephemeral runner to your control repository, and verify preflight isolation checks:

```bash
export OP_SA_TOKEN="<per-runtime-1password-sa-token>"
export RUNNER_REG_TOKEN="$(gh api -X POST repos/myorg/my-factory/actions/runners/registration-token --jq .token)"

# Local VM (auto-detects orb or limactl when location=local)
osf runtime bootstrap local \
  --factory-dir ./my-factory \
  --control-repo myorg/my-factory \
  --op-token-env OP_SA_TOKEN \
  --runner-token-env RUNNER_REG_TOKEN

# Remote VPS (reads ssh_host output from Terraform/OpenTofu)
osf runtime bootstrap hetzner-eu-1 \
  --factory-dir ./my-factory \
  --tf-dir infra/terraform/examples/hetzner \
  --control-repo myorg/my-factory \
  --op-token-env OP_SA_TOKEN \
  --runner-token-env RUNNER_REG_TOKEN
```

If this is your first time authenticating subscription CLIs under `osf-agent`, pass `--skip-harness-auth` during initial bootstrap and then authenticate once with `osf runtime bootstrap <name> --reauth` (or log in interactively under `sudo -u osf-agent` for CLIs like `agy`, `claude`, `muse`, or `opencode`).

> [!NOTE]
> Use `--dry-run` with `osf runtime bootstrap` to inspect the exact policy SHA-256 and provisioning steps before touching the target VM.

## Day-2 Operations

### Check policy drift and runner health

Whenever you edit `factory.yaml`, `runtimes/*.yaml`, `automations/*.md`, or `skills/*/SKILL.md`, check whether a VM's `/etc/osf/runner-policy.yaml` is out of date:

```bash
osf runtime status local --factory-dir ./my-factory
```

This reports whether `specSha256` on the host matches your local Git tree, along with `osf-runner.service` status (`active`/`inactive`) and auth checks for configured harnesses under `osf-agent`.

### Re-authenticate a CLI subscription

If the local CLI OAuth session expires:

```bash
osf runtime bootstrap local --factory-dir ./my-factory --reauth
```

This runs `sudo -u osf-agent HOME=/home/osf-agent codex login --device-auth` over your bootstrap transport.

### Decommission a runtime

Remove the GitHub Actions runner registration, stop `osf-runner.service`, and wipe `/etc/osf/env` and `/etc/osf/runner-policy.yaml`:

```bash
osf runtime revoke hetzner-eu-1 \
  --factory-dir ./my-factory \
  --tf-dir infra/terraform/examples/hetzner
```

## Troubleshooting

### Wrong target host or transport selected

`osf runtime` resolves the transport in this priority order:

1. `--host <host-or-ip>` (explicit CLI override)
2. Local `orb` or `limactl` binary when `location: local` in `runtimes/<name>.yaml` (unless `ssh.transport: ssh`)
3. `ssh.host` from `runtimes/<name>.yaml`
4. `ssh_host` output from `--tf-dir` (`tofu` or `terraform`)
5. `<runtime-name>.osf.internal` when `location: remote`, otherwise `<runtime-name>`

Pass `--host` or set `ssh.transport` explicitly in `runtimes/<name>.yaml` to override auto-detection.

### `Policy in sync: false` after merging changes

Run `osf runtime bootstrap <name> --factory-dir ./my-factory --skip-harness-auth` to push the updated `/etc/osf/runner-policy.yaml` and synchronize `specSha256`.
