# Cloudflare Ingress Setup

Deploy `cloudflare-ingress/`—a single Cloudflare Worker + SQLite `IngressGuardDO` Durable Object + 1-minute UTC Cron Trigger—using the official `cf` CLI (`cloudflare.config.ts`). The Worker routes webhooks declared in `triggers/*.yaml` at `POST /webhooks/<source>` and holds **zero** vault tokens, coding CLI credentials, or target repository contents.

## Prerequisites

- **Node.js 22+** and `npm`
- **Cloudflare account** with Workers enabled and a domain or `workers.dev` subdomain
- **Your compiled `manifest.json`** from `osf compile`
- **Private control repository** configured per [GitHub Control Plane Setup](./github-setup.md)

## 1. Create the Least-Privilege Dispatch Credential

1. Create a fine-grained Personal Access Token (or minimal App token) restricted to your **single private control repository** (`myorg/my-factory`):
   - **Repository access:** `Only select repositories` → `myorg/my-factory`
   - **Repository permissions:**
     - **Actions:** `Read and write` (required to trigger `workflow_dispatch`)
     - **Administration:** `Read-only` *(optional; required only if you enable the read-only dashboard and want live `online`/`busy`/`offline` status for self-hosted runners via `GET /actions/runners`)*
     - **Contents, Pull requests, Issues, Workflows:** `No access`
2. Keep this value ready for `GITHUB_DISPATCH_TOKEN` below.

## 2. Configure, Compile, and Deploy with `cf`

1. Set `CONTROL_REPO` in `cloudflare-ingress/cloudflare.config.ts` to your private factory repository (`"myorg/my-factory"`).
2. Compile your factory manifest, typecheck, and run unit tests:

```bash
osf compile /path/to/my-factory --out cloudflare-ingress/src/manifest.json
cd cloudflare-ingress
npm ci
npm run typecheck
npm test
```

3. Authenticate with Cloudflare and create a temporary `0600` JSON secrets file for the two runtime bindings declared in `cloudflare.config.ts`:

```bash
# Authenticate interactively (or export CLOUDFLARE_API_TOKEN and CLOUDFLARE_ACCOUNT_ID)
npx cf auth login

umask 077
cat > /tmp/osf-ingress-secrets.json <<EOF
{
  "GITHUB_WEBHOOK_SECRET": "$(openssl rand -hex 32)",
  "GITHUB_DISPATCH_TOKEN": "<fine-grained-actions-write-token>"
}
EOF

# Deploy the Worker, SQLite IngressGuardDO, and Cron Trigger with its secrets
npx cf deploy --secrets-file /tmp/osf-ingress-secrets.json
rm -f /tmp/osf-ingress-secrets.json
```

> [!NOTE]
> Copy the `GITHUB_WEBHOOK_SECRET` value before deleting `/tmp/osf-ingress-secrets.json`—you will paste it into your GitHub App webhook settings in the next step.

To rotate a single secret later without redeploying the entire config:

```bash
npx cf workers secrets update GITHUB_WEBHOOK_SECRET \
  --worker open-software-factory-ingress \
  --type secret_text \
  --text "<new-webhook-secret>"
```

## 3. Configure Webhook Secrets & Routes (`POST /webhooks/<name>`)

Every webhook entry under `triggers/<name>.yaml` (`type: webhook`) exposes `POST https://<your-worker-route>/webhooks/<name>` authenticated via the Cloudflare secret named in `auth.secretBinding`.

- **For `triggers/github.yaml` (`provider: github`):** Set **Webhook URL** to `https://<your-worker-route>/webhooks/github`, **Webhook secret** to `GITHUB_WEBHOOK_SECRET`, and subscribe to `Issues`, `Issue comment`, `Pull request review`, `Push`.
- **For external tools (`triggers/sentry.yaml`, `triggers/deploy.yaml`, etc.):** Add the secret named in `auth.secretBinding` via `npx cf workers secrets update <BINDING> --worker open-software-factory-ingress --type secret_text --text "<secret>"` and point your external service at `https://<your-worker-route>/webhooks/<name>`.
- *(Recommended)* Route webhooks on a dedicated domain (`hooks.<yourdomain>`) behind a Cloudflare WAF rule.

## 4. Automate Deploys on Signed Pushes to `main`

In your private `myorg/my-factory` repository:

1. Create a GitHub Environment named `cloudflare-ingress` (optionally add **Required reviewers**).
2. Add Environment secret `CLOUDFLARE_API_TOKEN` (with **Edit Cloudflare Workers** permission) and Environment variable `CLOUDFLARE_ACCOUNT_ID`.
3. Every push to `main` modifying `factory.yaml`, `secrets/*.yaml`, `triggers/*.yaml`, `runtimes/*.yaml`, `automations/*.md`, or `cloudflare-ingress/**` runs `.github/workflows/deploy-ingress.yml`, compiling `manifest.json` and running `npx cf deploy`.

## 5. Optional: Enable the Read-Only Operations Dashboard (Cloudflare Access)

The Worker can serve a strictly read-only operations overview (`GET /` and `GET /api/overview`) showing:
- **Zero-knowledge manifest overview:** `specSha256` fingerprint, project list (`secretCount` only), secret provider types/counts (zero vault names, URIs, or values), global skill slugs, and trigger readiness (**`SECRET BOUND`** vs **`MISSING SECRET`** for webhook Worker bindings).
- **Live runtime online status:** Matches each runtime's `runnerLabels` against GitHub Actions self-hosted runners (`online`, `busy`, `offline`; gracefully degrades to `unknown` with a non-blocking hint unless `GITHUB_DISPATCH_TOKEN` has `Administration: Read-only` on `CONTROL_REPO`).
- **Operations feed:** All automations, upcoming 24-hour UTC cron runs, recent GitHub Actions dispatches (including runs waiting for approval), and filterable **Webhook & Cron Logs** (`All`, `Webhooks`, `Cron`, `Rejected`) backed by `IngressGuardDO` telemetry.

It exposes zero write controls and zero secret values.

<p align="center">
  <img src="./assets/cloudflare-split-hosts.webp" alt="Cloudflare split-host ingress architecture: 01 PUBLIC WEBHOOKS hooks.<yourdomain> (POST /webhooks/<name>, HMAC-SHA256/Bearer verified, 404 on / and /api/*) and 02 OPERATOR DASHBOARD ops.<yourdomain> (GET / and GET /api/overview, Cloudflare Access Cf-Access-Jwt-Assertion verified, 404 on /webhooks/*) both routed to 03 IngressGuardDO (single Worker, zero vault secrets, deduplicates, 1m UTC cron, SQLite logs, ref-only dispatch, fail-closed by default)" width="100%" />
</p>

<p align="center">
  <img src="./assets/dashboard-preview.webp" alt="Preview of the Open Software Factory read-only Cloudflare Access dashboard showing zero-knowledge manifest strip, live runtime status, trigger secret readiness, automations table, 24h UTC schedule, recent GitHub Actions runs, and Webhook and Cron Logs" width="100%" />
</p>

1. Route two custom domains to the Worker so webhooks and the dashboard stay isolated:
   - `hooks.<yourdomain>` → GitHub App webhook endpoint (`POST /webhooks/github`)
   - `ops.<yourdomain>` → Dashboard UI (`GET /` and `GET /api/overview`)
2. In **Cloudflare Zero Trust → Access → Applications**, create a **Self-hosted** application protecting `ops.<yourdomain>` with a reusable **Allow** policy restricted to your operator email(s). Because `hooks.<yourdomain>` only serves `/webhooks/github`, no Access **Bypass** rule is needed.
3. Copy your Access **Team Domain** (for example `https://myteam.cloudflareaccess.com`) and Application **Audience (AUD) Tag**.
4. Set `WEBHOOK_HOST`, `DASHBOARD_HOST`, `DASHBOARD_ENABLED`, `ACCESS_TEAM_DOMAIN`, and `ACCESS_AUD` in `cloudflare-ingress/cloudflare.config.ts`, then redeploy with `npx cf deploy`:

   ```ts
   WEBHOOK_HOST: bindings.text("hooks.yourdomain.com"),
   DASHBOARD_HOST: bindings.text("ops.yourdomain.com"),
   DASHBOARD_ENABLED: bindings.text("true"),
   ACCESS_TEAM_DOMAIN: bindings.text("https://myteam.cloudflareaccess.com"),
   ACCESS_AUD: bindings.text("<your-access-aud-tag>"),
   ```

> [!IMPORTANT]
> When `DASHBOARD_ENABLED` is `"true"`, `ACCESS_TEAM_DOMAIN` and `ACCESS_AUD` are mandatory. The Worker fails closed (`503` if misconfigured, `401` on any missing or invalid `Cf-Access-Jwt-Assertion` JWT), and returns `404` if dashboard paths are requested on `WEBHOOK_HOST` or webhooks are sent to `DASHBOARD_HOST`.

## Verify

Check the health endpoint on your deployed Worker route:

```bash
curl -fsS https://<your-worker-route>/healthz
```

Expected response:

```json
{
  "ok": true,
  "schemaVersion": "osfs/0.1",
  "factoryName": "my-factory",
  "webhooks": 1,
  "routes": 1,
  "cronJobs": 0
}
```

Next, label a test issue on a target repository (`autopilot`) and inspect **GitHub App → Advanced → Recent Deliveries** for a `202` response (`{"status":"dispatched",...}`). If you enabled the dashboard, visit `https://<your-worker-route>/` (signed in via Cloudflare Access) and confirm `curl -i https://<your-worker-route>/api/overview` without a JWT returns `401`.

## Troubleshooting

- **`401 Invalid webhook signature`:** Confirm `GITHUB_WEBHOOK_SECRET` on the Worker matches the secret configured on your GitHub App without trailing whitespace.
- **`200 {"status":"ignored","reason":"actor_not_allowed"}`:** Your numeric GitHub user ID is missing from `github.allowedActorIds` in `factory.yaml` / compiled `manifest.json`.
- **`200 {"status":"ignored","reason":"external_fork"}`:** Pull request review webhooks from forked repositories are intentionally blocked before dispatch.
- **`200 {"status":"ignored","reason":"duplicate"}` or `429 rate_limited`:** `IngressGuardDO` deduplicated a repeated `X-GitHub-Delivery` ID or the project exceeded `RATE_LIMIT_MAX_PER_HOUR` (default `60`).
