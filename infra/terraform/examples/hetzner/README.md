# Remote Hetzner VPS Runtime Example

Provisions an isolated Ubuntu 24.04 LTS remote worker with **zero public inbound ports** (`hcloud_firewall` drops all inbound traffic; SSH and `osf runtime bootstrap` connect strictly over your WireGuard mesh).

```bash
export HCLOUD_TOKEN="..."
export TF_VAR_operator_ssh_public_key="$(cat ~/.ssh/id_ed25519.pub)"
export TF_VAR_mesh_preauth_key="<single-use-10m-tag-locked-key>"

terraform init
terraform apply

# Commission 1Password SA token, immutable runner-policy.yaml, GitHub runner, and codex auth:
osf runtime bootstrap hetzner-eu-1 --tf-dir . --control-repo myorg/my-factory
```
