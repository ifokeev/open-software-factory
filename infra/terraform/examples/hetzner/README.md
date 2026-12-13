# Remote Hetzner VPS Runtime Example

Provisions an isolated Ubuntu 24.04 LTS worker VM using [../../modules/osf-linux-vm](../../modules/osf-linux-vm/main.tf) with **zero public inbound ports** (`hcloud_firewall` drops all inbound traffic; SSH and `osf runtime bootstrap` connect strictly over your Tailscale/Headscale WireGuard mesh). See [Runtimes & VM Provisioning](../../../../docs/runtimes.md) for full lifecycle details.

## Variables

| Variable | Default | Description |
| --- | --- | --- |
| `runtime_name` | `"hetzner-eu-1"` | Runtime ID matching `runtimes/<name>.yaml` |
| `server_type` | `"cx22"` | Hetzner Cloud server type |
| `location` | `"fsn1"` | Hetzner Cloud datacenter location |
| `operator_ssh_public_key` | *(required)* | Operator SSH public key for `osf-admin` |
| `mesh_control_url` | `""` | Leave empty for Tailscale Free, or pass your Headscale HTTPS URL |
| `mesh_preauth_key` | *(required)* | Sensitive single-use 10-minute pre-auth key (`tag:osf-runtime`) |

## Usage

```bash
export HCLOUD_TOKEN="..."
export TF_VAR_operator_ssh_public_key="$(cat ~/.ssh/id_ed25519.pub)"
export TF_VAR_mesh_preauth_key="<single-use-10m-tag-locked-key>"

terraform init
terraform apply

# Commission /etc/osf/env, immutable runner-policy.yaml, actions/runner, and codex auth:
osf runtime bootstrap hetzner-eu-1 \
  --factory-dir /path/to/my-factory \
  --tf-dir . \
  --control-repo myorg/my-factory \
  --op-token-env OP_SA_TOKEN \
  --runner-token-env RUNNER_REG_TOKEN
```
