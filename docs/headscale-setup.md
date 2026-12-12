# Self-Hosted Headscale Micro-VPS (Optional Management Overlay)

Deploy a tiny €4/mo micro-VPS running Headscale + Caddy + Litestream continuous SQLite backups to Cloudflare R2.

> **Critical DNS Rule:** Point `mesh.<yourdomain>` directly to `ipv4_public` with Cloudflare Proxy set to **DNS Only (Gray Cloud)**. Cloudflare's orange-cloud proxy strips `Upgrade: tailscale-control-protocol` on `POST /ts2021` requests.

## 1. Provision the Micro-VPS

```bash
cd infra/terraform/examples/headscale-hetzner
export HCLOUD_TOKEN="..."
export TF_VAR_server_domain="mesh.example.com"
export TF_VAR_operator_ssh_public_key="$(cat ~/.ssh/id_ed25519.pub)"
export TF_VAR_r2_endpoint="https://<account-id>.r2.cloudflarestorage.com"

terraform init
terraform apply
```

Create a Cloudflare **DNS-Only (Gray Cloud)** `A` record for `mesh.example.com` -> `ipv4_public`.

## 2. Enable Continuous SQLite Backups to R2 (Post-Boot)

Stream R2 credentials directly over SSH (never put them in `user_data`):

```bash
ssh osf-admin@mesh.example.com "sudo tee /etc/litestream.env >/dev/null" <<'EOF'
LITESTREAM_ACCESS_KEY_ID=<r2-access-key>
LITESTREAM_SECRET_ACCESS_KEY=<r2-secret-key>
EOF
ssh osf-admin@mesh.example.com "sudo chmod 0600 /etc/litestream.env && sudo systemctl enable --now litestream.service"
```

## 3. Create Operator & Mint Ephemeral Runtime Pre-Auth Keys

```bash
# On the Headscale box over SSH (admin CLI stays bound to localhost only):
ssh osf-admin@mesh.example.com "sudo headscale users create operator"
ssh osf-admin@mesh.example.com "sudo headscale preauthkeys create --user operator --expiration 10m --tags tag:osf-runtime"
```

Pass that single-use 10-minute key as `TF_VAR_mesh_preauth_key` when provisioning any worker VM, and set `mesh.controlUrl: "https://mesh.example.com"` in `factory.yaml`.
