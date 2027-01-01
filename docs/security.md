# Security Model

Open Software Factory assumes the coding CLI harness (and any repository code or prompt it reads) is **untrusted**. Every trust boundary enforces least privilege, explicit allowlists, and defense in depth.

## Trust Zones & Blast Radius

<p align="center">
  <img src="./assets/secrets-boundaries.webp" alt="Secret trust boundaries: Secret flow goes 01 GIT REPO secrets/ (secrets/<id>.yaml and *.enc.yaml, zero plaintext keys in Git) to 02 VM BROKER osf-broker (/etc/osf/env 0600, resolves project allowlist, scrubs master vault tokens) to 03 VM AGENT osf-agent (codex and claude-code, scoped run secrets only, redacted log streams). Isolated separately below with zero vault access: OUTSIDE SECRET PATH CLOUDFLARE EDGE (holds only Cloudflare Worker webhook HMAC/Bearer auth and GITHUB_DISPATCH_TOKEN, never reads secrets/ or vaults, no direct VM access)." width="100%" />
</p>

| Component | Credentials Held | Network Exposure | Worst-Case Compromise Impact |
| --- | --- | --- | --- |
| **Git Repo (`secrets/`)** | Zero plaintext secrets — only URI pointers (`op-app://...`) or SOPS-encrypted `secrets/*.enc.yaml` (`ENC[...]`) | Private GitHub repo + signed `main` ruleset | Requires compromised SOPS age key or external provider token to decrypt. |
| **Cloudflare Ingress Worker** | Webhook auth bindings (`GITHUB_WEBHOOK_SECRET`, optional `WEBHOOK_SECRET_*`), fine-grained `GITHUB_DISPATCH_TOKEN` (`actions:write` on control repo only) | Public HTTPS (`POST /webhooks/<source>`) + optional Cloudflare WAF | Attacker can only send `workflow_dispatch` reference pointers; GitHub webhooks re-verify via GitHub API, and generic webhooks pause at `approvalEnvironment` by default. |
| **Private Control Repo (`main`)** | None (`workflow_dispatch` only; `cloudflare-ingress` Env holds CF deploy token) | GitHub private repo + signed-commit ruleset | Requires compromised operator signing key to alter `factory.yaml`, `secrets/`, `triggers/`, or workflows. |
| **VM Broker (`osf-broker`)** | Host `/etc/osf/env` (per-runtime provider token or SOPS age key path, `0600`), ephemeral 1h single-repo GitHub App token | Outbound HTTPS only; **zero** public inbound ports | Bounded to repositories listed in `/etc/osf/runner-policy.yaml` and vaults/files accessible to that single VM. |
| **VM Agent (`osf-agent`)** | Local CLI subscription (`~/.codex/auth.json`) + project-allowlisted secrets only | Inherits VM outbound rules; cannot SSH to operators or peer VMs | Cannot read `/etc/osf/env`, master vault tokens, or GitHub App credentials; cannot push to protected branches or `.github/workflows/**`. |

## Enforced Controls

### 1. Three-User VM Isolation & Host-Immutable Policy

<p align="center">
  <img src="./assets/vm-isolation.webp" alt="Isolated Ubuntu 24.04 VM three-user boundary: 01 BOOTSTRAP ONLY osf-admin to 02 PRIVILEGED BROKER osf-broker to 03 UNTRUSTED SANDBOX osf-agent with zero /etc/osf/env access" width="100%" />
</p>

Provisioned Linux VMs separate duties across three non-root OS accounts:

- `osf-admin`: Operator bootstrap account with `sudo` used only during `osf runtime bootstrap`, `status`, and `revoke`.
- `osf-broker`: Runs `actions/runner` and `osf-run`. Reads `/etc/osf/env` (`0600 osf-broker:osf-broker`) and has passwordless `sudo -n -u osf-agent` restricted to `/usr/local/bin/osf-run --agent-exec`.
- `osf-agent`: Executes the configured harness CLI (`codex`, `claude-code`, `antigravity`, `muse`, `deepseek`, `opencode`, etc.) inside `/var/lib/osf/work` with no login shell (`/usr/sbin/nologin`) and no read access to `/etc/osf/env`.

Before launching any harness, `osf-run` enforces `/etc/osf/runner-policy.yaml` (`0644 root:root`):

- Target repository must appear in `allowedRepos`.
- Triggering actor must appear in `allowedActorIds`.
- Harness command must match `allowedHarnesses`.
- Working directory must resolve inside `workdirRoot`.
- `specSha256` hashes `factory.yaml`, `secrets/*.yaml`, `triggers/*.yaml`, `runtimes/*.yaml`, `automations/*.md`, and `skills/*/SKILL.md` so `osf runtime status` detects any drift between Git and the VM.

### 1b. Strictly Validated `secrets/` Directory

All credential providers (`secrets/<id>.yaml`) and optional SOPS-encrypted bundles (`secrets/*.enc.yaml`) live in `secrets/`:

- `osf validate` rejects `.env`, `.key`, `.pem`, `.json`, and plaintext values anywhere in `secrets/` or `triggers/`.
- `osf doctor secrets .` performs value-free static scanning of `factory.yaml`, `secrets/`, `triggers/`, `runtimes/`, `automations/`, `skills/`, and workflows (never echoing leaked literals), and runs in starter CI (`validate-factory.yml`).
- Every `secrets/*.enc.yaml` file must contain a top-level `sops:` metadata block and have every leaf value encrypted (`ENC[...]`), preventing unencrypted values from being committed under `secrets/`.

### 1c. Deterministic `checks:`, Read-Only `review:`, & Run Receipts

When an automation declares post-agent `checks:` or a cross-harness `review:`, `osf-run` executes both inside the same `osf-agent` privilege-dropped sandbox (`ScrubMasterEnv` + `RedactingWriter`) without exposing GitHub App tokens or master vault credentials, runs the reviewer harness with `SandboxMode: "read-only"`, aborts before pushing on failing required checks or `REQUEST_CHANGES` (when `failOnRequestChanges: true`), and records a SHA-256 hashed `RunReceipt` (`--receipt-file` + PR provenance).

### 2. Double-Layer Env Scrubbing & Stream Redaction

`osf-broker` drops privileges via `sudo -n -u osf-agent /usr/local/bin/osf-run --agent-exec --env-file <json> -- <cmd> [args...]`. Both the broker (`ScrubMasterEnv`) and `--agent-exec` strip master provider variables before `syscall.Exec`:

- `OP_*` (1Password)
- `SOPS_*` (SOPS / age)
- `BWS_*` (Bitwarden Secrets Manager)
- `VAULT_*` (HashiCorp Vault)
- `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN`
- `GOOGLE_APPLICATION_CREDENTIALS`
- `GITHUB_APP_PRIVATE_KEY`, `GH_TOKEN`, `GITHUB_TOKEN`, `OSF_RECEIPT_CALLBACK_SECRET`

Only secrets explicitly declared under `projects.<id>.secrets` are injected (`env` or `0600` ephemeral file shredded on exit). All stdout/stderr from the child harness passes through a chunk-safe `RedactingWriter` that masks plaintext, standard base64, raw base64, and URL-encoded forms of resolved secrets (plus ephemeral GitHub App tokens), and emits `::add-mask::` annotations when running in GitHub Actions.

### 3. Anti-Forgery Re-Verification & External Fork Isolation

When `--clone-and-pr` is set:

- `osf-run` parses the GitHub App PEM key in memory via `githubapp.ParseRSAPrivateKey` and mints a **1-hour installation token scoped strictly to the single target repo**.
- `VerifyEvent` handles `webhook` triggers by preset:
  - For `provider: github`, `VerifyEvent` re-fetches the issue, comment, PR, or review directly from the GitHub API rather than trusting `workflow_dispatch` inputs, verifies the actor against `allowedActorIds`, and **rejects external-fork pull requests**.
  - For `provider: generic`, `osf validate` and `ResolveDispatch` require `approvalEnvironment` unless `trustCloudflareHmac: true` is explicitly declared, and `externalId` values are strictly bounded by `^[a-zA-Z0-9._:/-]{1,128}$` (raw webhook bodies are never forwarded).
- If `--verify-commit-sig` is enabled, `osf-run` verifies the GPG/SSH commit signature on the control repo checkout before reading any automation prompt.

### 4. Branch & Workflow File Guardrails

After the agent exits, `osf-broker` inspects git status and diff before committing or pushing:

- Any addition, modification, or deletion matching `.github/workflows/` (case-insensitive) aborts the push immediately.
- Branch names must stay under `github.branchPrefix` (default `factory/`) and cannot target protected branches (`main`, `master`).
- Pull requests are opened as drafts when `github.draftPrOnly: true`.

### 4b. Tier 1/2/3 State Boundaries & Secret-Leak Refusal

- **Deterministic PR Resume & Allowlisted Feedback:** Resumed Draft PRs inject `<!-- osf-receipt:v1 ... -->` metadata plus up to 3 recent review or issue comments strictly authored by `github.allowedActorIds` (comments from unallowlisted GitHub users are silently dropped).
- **Signed Telemetry Callbacks:** `OSF_RECEIPT_CALLBACK_SECRET` is listed in `MasterSecretEnvVars` and scrubbed from every `osf-agent` and `checks:` child environment so untrusted agents cannot forge `POST /callbacks/receipt` calls to `IngressGuardDO`.
- **Cross-Run State Isolation (`state:` & `artifacts/`):** `osf validate` and `OrphanBranchStore` forbid targeting `main`, `master`, or `.github/*`. Before saving `OSF_STATE_OUT` or `OSF_ARTIFACTS_OUT_DIR` files, `osf-run` rejects size overflows, symlinks, `..` / `.github/workflows/` paths, sensitive credential keys, known token prefixes (`ghp_`, `sk-`, `ops_eyJ`), and any resolved project secrets (`NewRedactingWriter` mismatch).
- **Pluggable Artifact Stores & Zero-Knowledge Manifest:** `artifacts/<id>.yaml` configurations reuse `secrets/` `*Ref` URIs and never store plaintext credentials. On the VM, `osf-run` mints short-lived scoped credentials (R2 temp keys, AWS STS prefix session policies, GCS Credential Access Boundaries, per-repo Cloudflare Artifacts tokens, or 1h GitHub App tokens), enforces `allowedArtifactStores` in `/etc/osf/runner-policy.yaml`, registers minted keys in `RedactingWriter`, strips ephemeral `downloadUrl` links before committing state metadata, and isolates object paths with unguessable base32 share keys (`GeneratePrivateShareKey`). `attachMode: presigned-read` is restricted to `r2`, `s3`, and `gcs`. Compiled `manifest.json` exposes only aggregate `artifactStoresCount` and `artifactStoreTypes`—never bucket names, account IDs, endpoints, ARNs, namespaces, repo names, paths, or `*Ref` URIs.
- **Dev-Only Dispatch Dry-Run:** In Cloudflare Ingress, `DRY_RUN_DISPATCH=true` short-circuits outbound `workflow_dispatch` calls **only** when `DASHBOARD_DEV_BYPASS_ACCESS=true` is also set; production ignores it completely, and HMAC/Bearer checks stay enforced in both modes.

### 5. Zero-Secrets Cloud-Init & Asymmetric Mesh ACLs

Terraform `cloud-init` templates (`osf-linux-vm` and `osf-headscale`) contain zero persistent credentials (no 1Password service account tokens, GitHub runner tokens, or R2 keys in cloud-init metadata). Post-boot secrets are streamed directly over authenticated SSH or the private overlay network. When Headscale is enabled, its ACL policy (`acl.hujson`) allows `group:operators` → `tag:osf-runtime` on ports `22` and `3000-9999` while denying runtime-to-operator and runtime-to-runtime connections.

## Adversarial Security Test Suite

`tests/security/security_test.go` verifies these boundaries end-to-end:

| Test | What It Audits |
| --- | --- |
| `TestSecurity_SecretExfiltrationDrill` | Confirms all 14 harness adapters (`codex`, `claude-code`, `antigravity`, `muse`, `deepseek`, `opencode`, `gemini`, `aider`, `goose`, `amp`, `cline`, `cursor`, `copilot`, `custom`) cannot see `OP_*`, `SOPS_*`, `AWS_*`, or App keys, and attempts to echo plaintext/base64/URL-encoded secrets are scrubbed and `inject: file` paths shredded. |
| `TestSecurity_CompromisedCloudflareForgedDispatch` | Confirms unauthorized `actorId` or `repo` dispatches are rejected by `ResolveDispatch` and `VerifyRun`. |
| `TestSecurity_ExternalForkAndSkillIsolation` | Confirms external fork PR reviews are rejected by `VerifyEvent`, global skills are staged read-only (`0444`), and repo-local skills override matching global slugs. |
| `TestSecurity_WorkflowFileAndProtectedBranchGuards` | Confirms `.github/workflows/**` edits (including mixed-case `.GitHub/Workflows/`) and pushes outside `factory/*` fail hard. |
| `TestSecurity_HostPolicyEnforcement` | Confirms `VerifyRun` denies unapproved repos, actors, harness commands, and `workdirRoot` path escapes. |
| `TestSecurity_HeadscaleAsymmetricACLAudit` | Audits `acl.hujson.tftpl` to confirm `group:operators` → `tag:osf-runtime` is one-way with zero reverse runtime rules. |
| `TestSecurity_CloudInitZeroSecretsAudit` | Audits `cloud-init.yaml.tftpl` files across VM and Headscale modules to verify zero embedded tokens or `LITESTREAM_SECRET_ACCESS_KEY` values. |
| `TestSecurity_StateSecretLeakAndTraversalRefusal` | Confirms `state.ValidateAndMerge` refuses secret values/signatures, path traversals, and symlink escapes; `osf validate` rejects `state.branch: main/master`; `ScrubMasterEnv` strips `OSF_RECEIPT_CALLBACK_SECRET`; and `manifest.json` stays zero-knowledge. |
| `TestSecurity_ArtifactStoreZeroKnowledgeAndPolicy` | Confirms `manifest.json` leaks zero bucket names, account IDs, endpoints, ARNs, namespaces, repos, paths, or `*Ref` URIs across all 6 store types; `policy.VerifyArtifactStore` rejects unlisted/tampered stores; `spec.ValidateDir` rejects plaintext secrets, non-YAML files, `..` prefixes, and `presigned-read` on `local`/`git-repo`; and `LocalS3Shim` + `S3Store` scrub minted keys, strip `downloadUrl`, and refuse secret-leaking state uploads. |

Run the security suite directly:

```bash
make test-security
```
