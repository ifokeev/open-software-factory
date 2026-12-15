# Coding Agent Harnesses

Open Software Factory executes coding tasks inside an isolated `osf-agent` sandbox using pluggable CLI **harnesses** declared in `runtimes/<name>.yaml`. You can mix **13 built-in adapters** (`codex`, `claude-code`, `antigravity`, `muse`, `deepseek`, `opencode`, `gemini`, `aider`, `goose`, `amp`, `cline`, `cursor`, `copilot`) with a **`custom`** adapter for any other non-interactive coding CLI.

Run `osf harnesses` to inspect all compiled-in adapters, binary names, and aliases from your CLI.

## Supported Harnesses

| Canonical Adapter | Aliases | Default Binary | Headless Mode | Auth Model |
| --- | --- | --- | --- | --- |
| `codex` | — | `codex` | `codex exec -C <workdir> -s <mode> --ephemeral --color never -o <summary> -` | ChatGPT subscription (`codex login`) or `OPENAI_API_KEY` |
| `claude-code` | `claude` | `claude` | `claude -p --output-format text --no-session-persistence --permission-mode <mode> --add-dir <skills>` | Claude Pro/Max (`claude` login) or `ANTHROPIC_API_KEY` |
| `antigravity` | `agy` | `agy` | `agy -p <prompt> --output-format text --mode <plan\|accept-edits --sandbox> \| --dangerously-skip-permissions --add-dir <skills>` | Google Antigravity account (`agy` login) |
| `muse` | `muse-code` | `muse` | `muse exec -p [--yolo] [--model <m>] <prompt>` | Meta account (`muse auth`) or `META_API_KEY` |
| `deepseek` | `dsh`, `deepseek-harness` | `dsh` | `dsh --profile headless [--model <m>] -` (prompt via stdin) | DeepSeek profile (`DSH_HOME`) or `DEEPSEEK_API_KEY` |
| `opencode` | `open-code` | `opencode` | `opencode run [--auto] [--model <provider/model>] <prompt>` | Multi-provider OAuth (`opencode auth login`) or provider API keys |
| `gemini` | `gemini-cli` | `gemini` | `gemini --approval-mode <plan\|auto_edit\|yolo> --output-format text -p <prompt>` | Google OAuth or `GEMINI_API_KEY` |
| `aider` | — | `aider` | `aider --yes-always --no-auto-commits --no-stream [--dry-run] --message <prompt>` | Provider API keys / `.aider.conf.yml` |
| `goose` | `goose-cli` | `goose` | `goose run --no-session --output-format text --text <prompt>` | Provider config / API keys |
| `amp` | `ampcode` | `amp` | `amp [--dangerously-allow-all] -x <prompt>` | Amp subscription (`amp login`) or `AMP_API_KEY` |
| `cline` | `cline-cli` | `cline` | `cline [--plan\|--auto-approve] <prompt>` | Provider API keys / Cline config |
| `cursor` | `cursor-agent` | `agent` | `agent -p --output-format text [--mode plan\|--force] <prompt>` | Cursor subscription (`agent login`) or `CURSOR_API_KEY` |
| `copilot` | `copilot-cli`, `github-copilot` | `copilot` | `copilot [--allow-all-tools] -p <prompt>` | GitHub Copilot subscription (`copilot login`) |
| `custom` | `generic` | *(required)* | Configurable `command`, `args` templates, and `promptMode` (`stdin` \| `arg`) | Subscription or scoped project secrets |

> [!NOTE]
> When `osf-run` drops privileges to `osf-agent`, it sets `HOME` to `osf-agent`'s home directory (and exports `OSF_SKILLS_DIR`) while stripping master vault and GitHub App credentials (`ScrubMasterEnv`). That lets each CLI load `/home/osf-agent/` subscription caches cleanly without accessing broker secrets.

## Configuring Multiple Harnesses in `runtimes/<name>.yaml`

Declare as many harnesses as you install on a runtime VM. Automations select one via `harness: <name>` (or inherit `defaults.harness` from `factory.yaml`):

<!-- osf-schema: runtime -->
```yaml
location: local
os: linux
arch: arm64
slots: 2
isolation: vm
runnerLabels: ["self-hosted", "osf", "local"]
harnesses:
  codex:
    command: "codex"
    authMode: subscription
    sandboxMode: workspace-write
  claude-code:
    command: "claude"
    authMode: subscription
    sandboxMode: workspace-write
  antigravity:
    command: "agy"
    authMode: subscription
    sandboxMode: workspace-write
  muse:
    command: "muse"
    authMode: subscription
    sandboxMode: workspace-write
  deepseek:
    command: "dsh"
    authMode: api-key
    sandboxMode: workspace-write
    model: "deepseek-reasoner"
  opencode:
    command: "opencode"
    authMode: subscription
    sandboxMode: workspace-write
    model: "anthropic/claude-sonnet-4"
projects: ["my-app"]
```

## Named Profiles (`adapter`) & Arbitrary CLIs (`custom`)

### Multi-profile reuse with `adapter`

Use `adapter` when you want two distinct harness entries backed by the same built-in CLI (for example, `opencode` pointing at a DeepSeek provider model alongside default `opencode`), or when overriding `args`:

<!-- osf-schema: runtime -->
```yaml
location: remote
os: linux
arch: x86_64
slots: 2
isolation: vm
runnerLabels: ["self-hosted", "osf", "hetzner-1"]
harnesses:
  opencode-deepseek:
    adapter: opencode
    command: "opencode"
    authMode: api-key
    sandboxMode: workspace-write
    model: "deepseek/deepseek-reasoner"
    args: ["--agent", "build"]
projects: ["my-app"]
```

### Integrating any other coding CLI with `adapter: custom`

Set `adapter: custom` to integrate any coding agent CLI without modifying Go code. Arguments are passed directly in `argv` (**never** via a shell) and support placeholder expansion for:

- `{{prompt}}` — full verified task prompt (plus staged global skill locations)
- `{{workdir}}` — checked-out target repository path inside `workdirRoot`
- `{{model}}` — configured `model` value
- `{{skillsDir}}` — read-only staged global skills directory (`OSF_SKILLS_DIR`)
- `{{sandboxMode}}` — configured `sandboxMode` (`read-only`, `workspace-write`, `danger-full-access`)
- `{{summaryFile}}` — ephemeral output file path inspected for `RunResult.Summary`

If `{{prompt}}` does not appear in `args`, set `promptMode: arg` to append the prompt as the final positional argument, or omit `promptMode` (default `stdin`) to stream the prompt via standard input:

<!-- osf-schema: runtime -->
```yaml
location: local
os: linux
arch: arm64
slots: 1
isolation: vm
runnerLabels: ["self-hosted", "osf", "local"]
harnesses:
  my-agent:
    adapter: custom
    command: "/usr/local/bin/my-coding-cli"
    authMode: subscription
    sandboxMode: workspace-write
    model: "fast-coder"
    args: ["exec", "--cwd", "{{workdir}}", "--model", "{{model}}", "--prompt", "{{prompt}}"]
    promptMode: arg
projects: ["my-app"]
```

## Repo-Local Skill Overrides Across Agents

When staging factory-wide `skills/<slug>/SKILL.md`, `osf-broker` automatically checks for repo-local overrides in `.agents/skills/`, `.codex/skills/`, `.claude/skills/`, `.gemini/skills/`, `.opencode/skills/`, `.muse/skills/`, `.deepseek/skills/`, `.cursor/skills/`, `.goose/skills/`, and `.cline/skills/` — letting any target repository override global factory skills without special wiring.
