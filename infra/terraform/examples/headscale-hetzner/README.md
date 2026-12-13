# Self-Hosted Headscale on Hetzner Example

Provisions a micro-VPS running Headscale + Caddy automatic TLS + Litestream continuous SQLite backups to Cloudflare R2 using [../../modules/osf-headscale](../../modules/osf-headscale/main.tf). Follow [Self-Hosted Headscale Setup](../../../../docs/headscale-setup.md) for Cloudflare DNS and post-boot Litestream configuration.

> [!CAUTION]
> Point `server_domain` (`A` / `AAAA`) to the `ipv4_public` output using **DNS Only (Gray Cloud)** in Cloudflare—orange-cloud proxying breaks `POST /ts2021` Tailscale upgrades.

## Variables

| Variable | Default | Description |
| --- | --- | --- |
| `server_domain` | *(required)* | Gray-cloud domain pointing to this VPS (e.g. `mesh.example.com`) |
| `operator_ssh_public_key` | *(required)* | Operator SSH public key for `osf-admin` |
| `operator_user` | `"operator@"` | Headscale operator user placed in `group:operators` |
| `r2_bucket` | `"osf-headscale-backups"` | Cloudflare R2 bucket for Litestream SQLite replication |
| `r2_endpoint` | `""` | Cloudflare R2 S3-compatible endpoint URL |
| `server_type` | `"cx22"` | Hetzner Cloud server type |
| `location` | `"fsn1"` | Hetzner Cloud location |
| `ssh_allowed_cidrs` | `["0.0.0.0/0", "::/0"]` | Allowed SSH CIDRs (restrict to your operator IP CIDRs in production) |

## Usage

```bash
export HCLOUD_TOKEN="..."
export TF_VAR_server_domain="mesh.example.com"
export TF_VAR_operator_ssh_public_key="$(cat ~/.ssh/id_ed25519.pub)"
export TF_VAR_ssh_allowed_cidrs='["<your-ip>/32"]'
export TF_VAR_r2_endpoint="https://<account-id>.r2.cloudflarestorage.com"

terraform init
terraform apply
```
