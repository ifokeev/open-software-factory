# GitHub Control Plane Setup (`open-software-factory`)

This guide walks through configuring the **GitHub Control Plane** for your private factory repository (e.g., `myorg/my-factory`).

---

## 1. Create & Harden Your Private Control Repository

1. Initialize your private factory repo using `osf init my-factory` and push it to a **private** GitHub repository (`myorg/my-factory`).
2. Under **Settings → Branches / Rulesets**, add a branch ruleset protecting `main`:
   - **Require signed commits** (SSH or GPG commit signing).
   - **Require pull request before merging** (and enable status check `Validate Factory Spec`).
   - **Block force pushes and branch deletions.**
3. Under **Settings → Actions → General**:
   - Set **Workflow permissions** to **Read repository contents and packages permissions** (least privilege).
   - Never expose org-wide self-hosted runners; register runners **exclusively** to `myorg/my-factory`.

---

## 2. Create the Target-Repo GitHub App (Zero GitHub Secrets)

Instead of storing a long-lived Personal Access Token in GitHub Secrets, create a private GitHub App whose private key lives **only in 1Password**:

1. Go to **GitHub Settings → Developer settings → GitHub Apps → New GitHub App**:
   - **Name:** `my-factory-worker` (private, *Only on this account*).
   - **Repository permissions:**
     - **Contents:** `Read & write`
     - **Pull requests:** `Read & write`
     - **Issues:** `Read & write`
     - **Metadata:** `Read-only` (auto-selected)
     - **Explicitly leave Workflows, Actions, and Administration as `No access`.**
2. Generate a private key (`.pem`) and store it inside a dedicated 1Password vault named `factory-github-app` (e.g., item `app`, field `private-key`).
3. Install the App **only on the specific target repositories** listed in `factory.yaml`.
4. Reference it in `factory.yaml`:

```yaml
github:
  appId: "123456"
  appPrivateKeyRef: "op-gh-app://app/private-key"
  allowedActorIds: [2017148]   # `gh api user --jq .id`
  branchPrefix: "factory/"
  draftPrOnly: true

secretProviders:
  op-gh-app:
    type: 1password
    vault: "factory-github-app"
```

At runtime, `osf-broker` fetches the `.pem` from `op-gh-app`, mints a **1-hour token scoped to that single repository**, clones into an isolated directory, drops privileges to `osf-agent` (**without** passing the GitHub token to `codex`), verifies the diff touches zero `.github/workflows/**` files, pushes a `factory/*` branch, and opens a **Draft PR**.

---

## 3. Target Repository Branch Rulesets

On every target product repository (`myorg/my-app`), configure a branch ruleset protecting `main`:
- Restrict pushes to `main` and require pull requests + CI checks before merge.
- Enable **Restrict updates / deletions** so a human maintainer always reviews and merges Draft PRs opened by `my-factory-worker`.

---

## 4. Optional Human Approval Gates (GitHub Environments)

1. In `myorg/my-factory`, open **Settings → Environments → New environment** (e.g., `production-gate`).
2. Enable **Required reviewers** and add your GitHub account(s).
3. Reference it in any automation's frontmatter:

```yaml
approvalEnvironment: production-gate
```

When triggered, `factory-dispatch.yml` runs the `plan` job, pauses in `approve` until you click **Approve and deploy** in GitHub UI or GitHub Mobile, and only then dispatches to your self-hosted VM runner.

---

## 5. Commission Your Isolated Runner VM

Run `osf runtime bootstrap <runtime>` from your laptop (see [infra/terraform/examples/local-vm/README.md](../infra/terraform/examples/local-vm/README.md) or [infra/terraform/examples/hetzner/README.md](../infra/terraform/examples/hetzner/README.md)):

```bash
export OP_SA_TOKEN="<per-runtime-1password-sa-token>"
export RUNNER_REG_TOKEN="$(gh api -X POST repos/myorg/my-factory/actions/runners/registration-token --jq .token)"

osf runtime bootstrap local \
  --factory-dir ./my-factory \
  --control-repo myorg/my-factory \
  --op-token-env OP_SA_TOKEN \
  --runner-token-env RUNNER_REG_TOKEN
```
