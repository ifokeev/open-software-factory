# Secrets Configuration

Open Software Factory keeps all credentials off Cloudflare and out of target agent environments until runtime. Plaintext secrets, `.env` files, and private keys are never committed to Git.

<p align="center">
  <img src="./assets/secrets-boundaries.webp" alt="Secret trust boundaries: Secret flow goes 01 GIT REPO secrets/ (secrets/<id>.yaml and *.enc.yaml, zero plaintext keys in Git) to 02 VM BROKER osf-broker (/etc/osf/env 0600, resolves project allowlist, scrubs master vault tokens) to 03 VM AGENT osf-agent (codex and claude-code, scoped run secrets only, redacted log streams). Isolated separately below with zero vault access: OUTSIDE SECRET PATH CLOUDFLARE EDGE (holds only Cloudflare Worker webhook HMAC/Bearer auth and GITHUB_DISPATCH_TOKEN, never reads secrets/ or vaults, no direct VM access)." width="100%" />
</p>

## How Secret Wiring Works

Wiring secrets uses two halves:

1. **Provider declaration (`secrets/<id>.yaml`)** defines **which backend** to query and the **vault/prefix/file ceiling** `<id>` is allowed to read.
2. **Project allowlist (`factory.yaml`)** maps environment variable names under `projects.<project>.secrets` (and optionally `github.appPrivateKeyRef`) to `<id>://<path>` URIs.

Host provider credentials (`OP_SERVICE_ACCOUNT_TOKEN`, `SOPS_AGE_KEY_FILE`, `BWS_ACCESS_TOKEN`, `VAULT_TOKEN`, AWS/GCP creds) live **only** in `/etc/osf/env` (`0600 osf-broker:osf-broker`) on the Linux VM — never in `factory.yaml`, GitHub Secrets, or Cloudflare.

---

## Provider Recipes

### 1. 1Password (`type: 1password`) — Recommended for Production VMs

1. Create a dedicated 1Password vault for automation (e.g., `factory-my-app-prod`) and a 1Password Service Account with read access **only** to that vault.
2. Declare `secrets/op-app.yaml`:

   <!-- osf-schema: secret-provider -->
   ```yaml
   description: "Dedicated 1Password automation vault"
   type: 1password
   vault: "factory-my-app-prod"
   ```

3. Reference items in `factory.yaml` using `op-app://<item>/<field>` (which `osf-broker` resolves via `op read --no-newline "op://factory-my-app-prod/<item>/<field>"`):

   ```yaml
   github:
     appId: "123456"
     appPrivateKeyRef: "op-app://github-app/private-key"

   projects:
     my-app:
       repo: "myorg/my-app"
       defaultRuntime: "hetzner"
       secrets:
         NPM_TOKEN: "op-app://npm/token"
   ```

4. On your Linux VM, place `OP_SERVICE_ACCOUNT_TOKEN=ops_...` in `/etc/osf/env` (`chmod 0600`).

---

### 2. SOPS + `age` (`type: sops`) — Git-Committed Encrypted Secrets

1. Generate an `age` keypair (keep the private key off Git and copy it to `/etc/osf/age.key` on the VM):

   ```bash
   age-keygen -o age.key
   ```

2. Create plaintext YAML and encrypt it into `secrets/my-app.enc.yaml`:

   ```bash
   sops --encrypt --age <YOUR_AGE_PUBLIC_KEY> raw-secrets.yaml > secrets/my-app.enc.yaml
   rm raw-secrets.yaml
   ```

3. Declare `secrets/sops-prod.yaml`:

   <!-- osf-schema: secret-provider -->
   ```yaml
   description: "Git-committed SOPS age-encrypted project secrets"
   type: sops
   file: "secrets/my-app.enc.yaml"
   ```

4. Reference nested YAML keys in `factory.yaml` (`keys/signing` extracts `["keys"]["signing"]`):

   ```yaml
   projects:
     my-app:
       repo: "myorg/my-app"
       defaultRuntime: "local"
       secrets:
         SIGNING_KEY:
           ref: "sops-prod://keys/signing"
           inject: file
   ```

5. On the VM, set `SOPS_AGE_KEY_FILE=/etc/osf/age.key` in `/etc/osf/env`.

---

### 3. Local Host Environment (`type: env`) — Quick Local Testing

Used out of the box in `osf init` (`secrets/local-env.yaml`):

<!-- osf-schema: secret-provider -->
```yaml
description: "Local host environment variable secrets provider"
type: env
prefix: "OSF_DEV_"
```

A reference `local-env://npm/token` uppercases and normalizes `/`, `.`, and `-` into underscores (`OSF_DEV_NPM_TOKEN`). Set `OSF_DEV_NPM_TOKEN=...` in `/etc/osf/env` on the VM (or your shell when running `osf-run --dry-run` locally).

---

### 4. Other Supported Providers

All providers share the same `<id>://<path>` syntax and reject `..` path traversal:

| `type` | Example `secrets/<id>.yaml` | VM Host Prerequisites (`osf-broker`) | Reference Resolution |
| --- | --- | --- | --- |
| `os-keychain` | `type: os-keychain`<br>`servicePrefix: "osf-dev"` | macOS `security` or Linux `secret-tool` | `service=<servicePrefix>-<firstSeg>`, `account=<secondSeg or default>` |
| `aws-secrets-manager` | `type: aws-secrets-manager`<br>`region: "us-east-1"`<br>`prefix: "osf/prod/"` | `aws` CLI + IAM role or creds in `/etc/osf/env` | `aws secretsmanager get-secret-value --region <region> --secret-id "<prefix><path>"` |
| `bitwarden` | `type: bitwarden`<br>`projectId: "<uuid>"` | `bws` CLI + `BWS_ACCESS_TOKEN` in `/etc/osf/env` | Matches item where `key == <path>` via `bws secret list` |
| `vault` | `type: vault`<br>`mount: "kv"`<br>`prefix: "osf/prod"`<br>`address: "https://vault.internal:8200"` | `vault` CLI + `VAULT_TOKEN` in `/etc/osf/env` | `vault kv get -mount=<mount> -field=<field> <prefix>/<path>` (append `#<field>`, default `value`) |
| `gcp-secret-manager` | `type: gcp-secret-manager`<br>`projectId: "my-gcp-proj"`<br>`prefix: "osf-"` | `gcloud` CLI + service account / ADC | `gcloud secrets versions access latest --project=<projectId> --secret="<prefix><path-with-dashes>"` |

---

## Wiring & Injection Modes (`factory.yaml`)

Each secret key under `projects.<id>.secrets` must match `^[A-Z_][A-Z0-9_]*$`:

- **Environment variable injection (default):**

  ```yaml
  secrets:
    STRIPE_TEST_KEY: "op-app://stripe/test-key"
  ```

- **Ephemeral file injection (`inject: file`):** `osf-broker` writes the secret to a `0600` temp file, exports its path as `$SIGNING_KEY`, and shreds the file when the coding agent exits.

  ```yaml
  secrets:
    SIGNING_KEY:
      ref: "sops-prod://keys/signing"
      inject: file
  ```

---

## Cloudflare Trigger Secrets (`triggers/*.yaml`)

Incoming webhook HMAC keys (`GITHUB_WEBHOOK_SECRET`, `WEBHOOK_SECRET_*`) and `GITHUB_DISPATCH_TOKEN` do **not** go in `secrets/`. They authenticate ingress requests on Cloudflare Workers (`triggers/<name>.yaml` references only the binding name via `auth.secretBinding`) and never interact with vaults or VMs. See [Cloudflare Ingress Setup](./cloudflare-setup.md#3-configure-worker-secrets).

---

## Validate & Dry-Run Locally

Run `osf validate` to enforce [secret-provider.schema.json](../schemas/secret-provider.schema.json) and all security checks:

```bash
osf validate my-factory
```

`osf validate` fails immediately if:
- Any `.env`, `.key`, `.pem`, `.json`, or plaintext credential file exists in `secrets/` or `triggers/`.
- Any `secrets/*.enc.yaml` file lacks top-level `sops:` metadata or contains unencrypted leaf values without `ENC[...]`.
- A `<provider-id>://<path>` URI references an undeclared provider file or contains `..` path traversal.

Verify the full execution plan without executing a coding agent:

```bash
osf-run \
  --factory-dir my-factory \
  --automation fix-issue \
  --repo myorg/my-app \
  --actor-id 12345 \
  --dry-run
```
