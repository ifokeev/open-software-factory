# GitHub Control Plane Setup

Configure your private factory repository, a scoped Target-Repo GitHub App with no long-lived PATs in GitHub Secrets, target repository protections, and optional human approval gates.

## Prerequisites

- `osf` CLI installed ([Installation](../README.md#installation))
- `gh` CLI authenticated to your GitHub account (or browser access to GitHub Settings)
- A configured secret provider vault for the GitHub App private key (examples below use 1Password)

## 1. Create and Harden Your Private Control Repository

1. Scaffold a factory repository locally and initialize Git:

   ```bash
   osf init my-factory
   cd my-factory
   git init -b main
   ```

2. Push it to a **private** GitHub repository (for example `myorg/my-factory`).
3. Under **Settings → Rules → Rulesets**, create a ruleset protecting `main`:
   - Enable **Require signed commits** (SSH or GPG commit signing).
   - Enable **Require a pull request before merging** and require the `Validate Factory Spec` status check.
   - Enable **Block deletions** and block force pushes.
4. Under **Settings → Actions → General**:
   - Set **Workflow permissions** to **Read repository contents and packages permissions**.
   - Never register organization-wide self-hosted runners; bind runners strictly to `myorg/my-factory`.

## 2. Create Your Own Target-Repo GitHub App

<p align="center">
  <img src="./assets/github-app-setup.webp" alt="Self-hosted Target-Repo GitHub App flow: 01 YOUR GITHUB ACCOUNT Private GitHub App (installed on selected repos, Contents, Issues and PRs only, no Actions/Workflows access) to 02 YOUR SECRET VAULT Store .pem Key (1Password, SOPS, Vault, wired via appPrivateKeyRef) to 03 VM BROKER Mint 1h Token (scoped to 1 target repo, verifies numeric actor ID, hidden from osf-agent) to 04 TARGET REPO Draft PR Only (factory/* branch guard, blocks .github/workflows, human reviews and merges)" width="100%" />
</p>

> [!NOTE]
> Open Software Factory is **100% self-hosted**—there is no shared central GitHub App operated by a third party. You create your own private GitHub App inside your own GitHub account or organization, install it only on the target repositories allowed in `factory.yaml`, and keep its `.pem` key inside your own [secret provider](./secrets.md) (never in GitHub Secrets or Cloudflare).

Instead of storing a long-lived Personal Access Token in GitHub Secrets, create a private GitHub App whose private key stays in 1Password (or another [secret provider](./secrets.md)):

1. Go to **GitHub Settings → Developer settings → GitHub Apps → New GitHub App**:
   - **Name:** `my-factory-worker`
   - **Where can this GitHub App be installed?** Select **Only on this account**.
   - **Repository permissions:**
     - **Contents:** `Read & write`
     - **Pull requests:** `Read & write`
     - **Issues:** `Read & write`
     - **Metadata:** `Read-only` (selected automatically)

> [!IMPORTANT]
> Leave **Workflows**, **Actions**, and **Administration** set to **No access** on the Target-Repo GitHub App.

2. Generate a private key (`.pem`) and store it in a dedicated 1Password vault such as `factory-github-app` (for example item `app`, field `private-key`).
3. Install the App **only on the specific target repositories** declared in `factory.yaml`.
4. Look up your numeric GitHub user ID and update `factory.yaml`:

> [!TIP]
> `osf init` automatically populates `github.allowedActorIds` using `gh api user` whenever `gh` is installed and authenticated. You can also run `gh api user --jq .id` (or `gh api users/<username> --jq .id` for collaborators) manually. Open Software Factory requires numeric GitHub user IDs rather than usernames because GitHub usernames can be renamed and re-registered by someone else, whereas numeric user IDs are immutable.

```yaml
# factory.yaml
github:
  appId: "123456"
  appPrivateKeyRef: "op-gh-app://app/private-key"
  allowedActorIds:
    - 2017148 # your-github-username
  branchPrefix: "factory/"
  draftPrOnly: true
```

And define `op-gh-app` in `secrets/op-gh-app.yaml`:

```yaml
type: 1password
vault: "factory-github-app"
```

At execution time, `osf-broker` fetches the `.pem` from `op-gh-app`, mints a **1-hour token scoped to that single repository**, clones into an isolated directory under `workdirRoot`, drops privileges to `osf-agent` without passing the GitHub token to the coding CLI, verifies zero `.github/workflows/**` changes, pushes a `factory/*` branch, and opens a Draft PR.

## 3. Protect Target Product Repositories

On every target repository (`myorg/my-app`), add a branch ruleset on `main`:

- Require pull requests and CI checks before merging to `main`.
- Restrict direct pushes and deletions so a human maintainer always reviews and merges Draft PRs created by the App.

## 4. Configure Optional Human Approval Gates

<p align="center">
  <img src="./assets/approval-flow.webp" alt="Human approval gate: JOB 01 PLAN on ubuntu-latest to JOB 02 APPROVE paused in GitHub Environment to JOB 03 EXECUTE on Isolated Linux VM" width="100%" />
</p>

1. In `myorg/my-factory`, open **Settings → Environments → New environment** (for example `production-gate`).
2. Enable **Required reviewers** and add the operators authorized to approve runs *(available on GitHub Pro / Team / Enterprise for private repositories; on GitHub Free, review Draft PRs directly instead)*.
3. Reference the environment in any automation's YAML frontmatter:

```yaml
approvalEnvironment: production-gate
```

When triggered, `.github/workflows/factory-dispatch.yml` runs `plan` on GitHub's `ubuntu-latest` runner, pauses in `approve` (`status: waiting`, also surfaced in your Cloudflare Dashboard and `osf status`) until an authorized reviewer clicks **Approve and deploy** in GitHub UI or GitHub Mobile, and only then starts `execute` on your Linux VM.

## 5. Commission a Runner VM

Provision and register your local or remote VM with `osf runtime bootstrap`. Follow [Runtimes & VM Provisioning](./runtimes.md) for full local and Terraform steps.

## Verify

1. Open a signed pull request in `myorg/my-factory` changing an automation prompt and confirm `.github/workflows/validate-factory.yml` passes `osf validate .` and `osf compile .`.
2. In **Actions → Open Software Factory Dispatch → Run workflow**, trigger `fix-issue` manually with `triggerType: manual` and confirm the `plan` job resolves your runtime labels and dispatches to the VM.

## Troubleshooting

- **Commit signature check fails (`--verify-commit-sig`):** Ensure your local `git config user.signingkey` and `gpg.format` match the ruleset and that GitHub recognizes the signing key on your account.
- **Dispatch rejected for actor:** Check that `github.allowedActorIds` contains your numeric GitHub user ID (not username string) and re-run `osf runtime bootstrap` to sync `/etc/osf/runner-policy.yaml`.
- **Token minting fails (`404` or `422`):** Confirm the Target-Repo GitHub App is installed on that specific repository under **Settings → Integrations → GitHub Apps**.
