# Local Linux VM Setup (OrbStack or Lima)

Keep your personal macOS `$HOME`, `~/.ssh`, and Keychain completely unmounted from the VM.

## Option A: OrbStack (Fastest on macOS)

```bash
orb create ubuntu:24.04 local
orb -m local sudo bash -c '
  id osf-admin || useradd -m -s /bin/bash -G sudo osf-admin
  id osf-broker || useradd -m -s /usr/sbin/nologin osf-broker
  id osf-agent || useradd -m -s /usr/sbin/nologin osf-agent
  install -d -m 0755 /etc/osf
  install -d -m 0775 -o osf-broker -g osf-agent /var/lib/osf/work
  install -d -m 0700 -o osf-agent -g osf-agent /home/osf-agent/.codex
'
# Copy your locally built linux/arm64 osf-run binary into the VM:
orb -m local sudo install -m 0755 ./bin/osf-run-linux-arm64 /usr/local/bin/osf-run

# Commission with osf runtime bootstrap:
osf runtime bootstrap local --factory-dir /path/to/my-factory --control-repo myorg/my-factory
```

## Option B: Lima

```bash
limactl start --name=local lima.yaml.example
osf runtime bootstrap local --factory-dir /path/to/my-factory --control-repo myorg/my-factory
```
