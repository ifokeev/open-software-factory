# Self-Hosted Headscale Setup

*(Optional)* Deploy a dedicated micro-VPS (~€4/month) running Headscale + Caddy automatic TLS + Litestream continuous SQLite backups to Cloudflare R2 as your private WireGuard control server. If you prefer Tailscale Free, leave `mesh.controlUrl: ""` in `factory.yaml` and skip this guide.

<p align="center">
  <img src="./assets/headscale-mesh.webp" alt="Asymmetric Headscale WireGuard mesh: 01 OPERATOR WORKSTATION group:operators (allows SSH :22 and dev ports :3000-9999 outbound to runtimes, denies reverse and peer traffic) to 02 REMOTE WORKER VMS tag:osf-runtime (UFW deny-all inbound, zero public ports), backed by HEADSCALE CONTROL MICRO-VPS (~4 EUR/mo, Cloudflare DNS Only gray cloud, 127.0.0.1 admin socket, Litestream to R2 backup)" width="100%" />
</p>

## Prerequisites

- **Terraform or OpenTofu**
- **Hetzner Cloud API token** (`HCLOUD_TOKEN`) or another Linux VPS provider
- **Cloudflare-managed domain** (for example `mesh.example.com`)
- **Cloudflare R2 bucket & S3 API credentials** (optional, for continuous Litestream backups)

## 1. Provision the Micro-VPS & Gray-Cloud DNS

> [!CAUTION]
> Point your domain's `A` / `AAAA` record directly to the server's public IP with Cloudflare Proxy set to **DNS Only (Gray Cloud)**. Cloudflare's orange-cloud proxy strips `Upgrade: tailscale-control-protocol` on `POST /ts2021` requests and breaks client registration.

The example module defaults `ssh_allowed_cidrs` to `["0.0.0.0/0", "::/0"]` for initial testing; restrict it to your operator IP CIDRs (`TF_VAR_ssh_allowed_cidrs='["<your-ip>/32"]'`) before applying in production.

```bash
cd infra/terraform/examples/headscale-hetzner
export HCLOUD_TOKEN="..."
export TF_VAR_server_domain="mesh.example.com"
export TF_VAR_operator_ssh_public_key="$(cat ~/.ssh/id_ed25519.pub)"
export TF_VAR_ssh_allowed_cidrs='["<your-ip>/32"]'
export TF_VAR_r2_endpoint="https://<account-id>.r2.cloudflarestorage.com"

terraform init
terraform apply
```

Create the Cloudflare **DNS Only (Gray Cloud)** `A` record for `mesh.example.com` pointing to the `ipv4_public` Terraform output.

## 2. Stream Litestream R2 Credentials Post-Boot

Cloud-init never embeds R2 secrets in instance metadata. Stream credentials directly over SSH after first boot:

```bash
ssh osf-admin@mesh.example.com "sudo tee /etc/litestream.env >/dev/null" <<'EOF'
LITESTREAM_ACCESS_KEY_ID=<r2-access-key>
LITESTREAM_SECRET_ACCESS_KEY=<r2-secret-key>
EOF
ssh osf-admin@mesh.example.com "sudo chmod 0600 /etc/litestream.env && sudo systemctl enable --now litestream.service"
```

## 3. Create the Operator & Mint Ephemeral Runtime Keys

Headscale's admin socket stays bound to `127.0.0.1` on the micro-VPS and enforces an asymmetric ACL (`acl.hujson`): `group:operators` can reach `tag:osf-runtime` on ports `22` and `3000-9999`, while runtimes cannot initiate connections to operators or peer runtimes.

```bash
ssh osf-admin@mesh.example.com "sudo headscale users create operator"
ssh osf-admin@mesh.example.com "sudo headscale preauthkeys create --user operator --expiration 10m --tags tag:osf-runtime"
```

Pass that single-use 10-minute key as `TF_VAR_mesh_preauth_key` when provisioning any worker VM via [Runtimes & VM Provisioning](./runtimes.md), and set `mesh.controlUrl: "https://mesh.example.com"` in `factory.yaml`.

## Verify

```bash
# Confirm registered nodes and tags
ssh osf-admin@mesh.example.com "sudo headscale nodes list"

# Confirm continuous R2 replication is healthy
ssh osf-admin@mesh.example.com "sudo systemctl status litestream.service --no-pager"
```

From your workstation joined as `operator@`, verify `ssh osf-admin@<runtime-name>` succeeds while outbound tests from inside a runtime VM cannot reach operator nodes.

## Troubleshooting

- **Clients fail to connect or hang during `POST /ts2021`:** Confirm the DNS record for `mesh.example.com` in Cloudflare is **DNS Only (Gray Cloud)**, not proxied.
- **Pre-auth key expired before VM finished cloud-init:** Keys expire after `10m`. Mint a fresh single-use key and run `sudo tailscale up --login-server=https://mesh.example.com --authkey=<key>` on the worker VM.
