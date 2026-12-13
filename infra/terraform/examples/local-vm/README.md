# Local Linux VM Example (OrbStack or Lima)

Provision an isolated local Ubuntu 24.04 LTS VM on macOS for running `codex` or `claude-code` with three-user separation (`osf-admin`, `osf-broker`, `osf-agent`). See [Runtimes & VM Provisioning](../../../../docs/runtimes.md) for full day-2 operations.

> [!WARNING]
> Keep your personal macOS `$HOME`, `~/.ssh`, and Keychain unmounted from the VM (`mounts: []` in [lima.yaml.example](./lima.yaml.example)).

## Option A: OrbStack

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

# Install released Linux binaries inside the VM (or build locally with `make build-all`):
orb -m local bash -c 'curl -fsSL https://raw.githubusercontent.com/ifokeev/open-software-factory/main/scripts/install.sh | OSF_INSTALL_DIR=/usr/local/bin sudo -E sh'
# orb -m local sudo install -m 0755 ./bin/osf-run-linux-arm64 /usr/local/bin/osf-run
# orb -m local sudo install -m 0755 ./bin/osf-linux-arm64 /usr/local/bin/osf

# Commission with osf runtime bootstrap:
osf runtime bootstrap local \
  --factory-dir /path/to/my-factory \
  --control-repo myorg/my-factory
```

## Option B: Lima

```bash
limactl start --name=local lima.yaml.example
osf runtime bootstrap local \
  --factory-dir /path/to/my-factory \
  --control-repo myorg/my-factory
```
