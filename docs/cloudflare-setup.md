# Cloudflare Ingress Bridge Setup (`open-software-factory`)

The Cloudflare Ingress Bridge (`cloudflare-ingress/`) runs **one Worker + one SQLite Durable Object (`IngressGuardDO`) + one Cron Trigger** using the `cf` CLI (`cloudflare.config.ts`). It has **zero access** to 1Password, OpenAI/Codex credentials, or target repository contents.

---

## 1. Create the Least-Privilege GitHub Dispatch Credential

1. Create a fine-grained Personal Access Token (or GitHub App) scoped strictly to your **single private control repository** (`myorg/my-factory`):
   - **Repository access:** `Only select repositories` → `myorg/my-factory`
   - **Repository permissions:**
     - **Actions:** `Read and write` (required to call `workflow_dispatch`)
     - **Contents / Pull requests / Issues / Workflows / Administration:** `No access`
2. Store this token as `GITHUB_DISPATCH_TOKEN` on the Cloudflare Worker.

---

## 2. Create the Cloudflare API Token & Deploy

1. In the Cloudflare dashboard, create an API token with **Edit Cloudflare Workers** permissions scoped to your account.
2. Update `CONTROL_REPO` in `cloudflare-ingress/cloudflare.config.ts` to match your private factory repo (`"myorg/my-factory"`).
3. Compile your factory manifest and deploy:

```bash
osf compile /path/to/my-factory --out cloudflare-ingress/src/manifest.json
cd cloudflare-ingress
npm install
npm run typecheck
npm test

# Interactive login or set CLOUDFLARE_API_TOKEN:
npx cf auth login
npx cf deploy
```

4. Provision the two runtime secrets on the Worker:

```bash
# Random 32-byte hex webhook secret shared with your GitHub App
openssl rand -hex 32 | npx wrangler secret put GITHUB_WEBHOOK_SECRET --name open-software-factory-ingress

# Fine-grained actions:write-only token for myorg/my-factory
npx wrangler secret put GITHUB_DISPATCH_TOKEN --name open-software-factory-ingress
```

*(Alternatively, pass `--secrets-file` to `cf deploy` as documented in `cf deploy --help`.)*

---

## 3. Wire the GitHub App Webhook & WAF

1. In your Target-Repo GitHub App settings:
   - **Webhook URL:** `https://<your-worker-route>/webhooks/github`
   - **Webhook secret:** the `GITHUB_WEBHOOK_SECRET` generated above
   - **Subscribe to events:** `Issues`, `Issue comment`, `Pull request review`, `Push`
2. *(Recommended)* Put the Worker behind a custom domain (`hooks.<yourdomain>`) and add a Cloudflare WAF custom rule limiting `POST /webhooks/github` to GitHub's published webhook IP ranges + rate limiting.

---

## 4. Enable Automatic Sync on Push to `main`

In your private `myorg/my-factory` repository:
1. Create a GitHub Environment named `cloudflare-ingress`.
2. Add Environment secret `CLOUDFLARE_API_TOKEN` and Environment variable `CLOUDFLARE_ACCOUNT_ID`.
3. Every signed push to `main` touching `factory.yaml` or `automations/*.md` runs `.github/workflows/deploy-ingress.yml`, compiling `manifest.json` and deploying atomically via `cf deploy`.
