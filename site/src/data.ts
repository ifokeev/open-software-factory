export interface HarnessItem {
  id: string;
  cliInvocation: string;
  authLabel: string;
  isolationSummary: string;
  binary: string;
  aliases: string;
  yamlSnippet: string;
  featured: boolean;
}

export const HARNESS_ITEMS: HarnessItem[] = [
  {
    id: "codex",
    cliInvocation: "codex exec",
    authLabel: "Subscription",
    isolationSummary: "Ephemeral CODEX_HOME · Auth symlinked read-only · Zero broker env",
    binary: "codex",
    aliases: "—",
    featured: true,
    yamlSnippet: `codex:
  command: "codex"
  authMode: subscription
  sandboxMode: workspace-write`,
  },
  {
    id: "claude-code",
    cliInvocation: "claude -p",
    authLabel: "Subscription",
    isolationSummary: "Isolated HOME · --no-session-persistence · --add-dir skills",
    binary: "claude",
    aliases: "claude",
    featured: true,
    yamlSnippet: `claude-code:
  command: "claude"
  authMode: subscription
  sandboxMode: workspace-write`,
  },
  {
    id: "antigravity",
    cliInvocation: "agy -p --mode accept-edits --sandbox",
    authLabel: "Google subscription",
    isolationSummary: "Isolated HOME · Read-only OSF_SKILLS_DIR · Scrubbed broker env",
    binary: "agy",
    aliases: "agy",
    featured: true,
    yamlSnippet: `antigravity:
  command: "agy"
  authMode: subscription
  sandboxMode: workspace-write`,
  },
  {
    id: "muse",
    cliInvocation: "muse exec -p",
    authLabel: "Meta account",
    isolationSummary: "Isolated HOME · --yolo only on danger-full-access · Redacted logs",
    binary: "muse",
    aliases: "muse-code",
    featured: true,
    yamlSnippet: `muse:
  command: "muse"
  authMode: subscription
  sandboxMode: workspace-write`,
  },
  {
    id: "deepseek",
    cliInvocation: "dsh --profile headless",
    authLabel: "API / Profile",
    isolationSummary: "Prompt via stdin · DeepSeek profile & API key scoped per project",
    binary: "dsh",
    aliases: "dsh, deepseek-harness",
    featured: true,
    yamlSnippet: `deepseek:
  command: "dsh"
  authMode: api-key
  sandboxMode: workspace-write`,
  },
  {
    id: "opencode",
    cliInvocation: "opencode run --auto",
    authLabel: "Multi-provider OAuth",
    isolationSummary: "Supports OAuth subscriptions or provider/model overrides via adapter",
    binary: "opencode",
    aliases: "open-code",
    featured: true,
    yamlSnippet: `opencode:
  command: "opencode"
  authMode: subscription
  sandboxMode: workspace-write
  model: "deepseek/deepseek-reasoner"`,
  },
  {
    id: "gemini",
    cliInvocation: "gemini --approval-mode auto_edit -p",
    authLabel: "Google OAuth / Key",
    isolationSummary: "Maps read-only -> plan, workspace-write -> auto_edit, danger -> yolo",
    binary: "gemini",
    aliases: "gemini-cli",
    featured: false,
    yamlSnippet: `gemini:
  command: "gemini"
  authMode: subscription
  sandboxMode: workspace-write`,
  },
  {
    id: "aider",
    cliInvocation: "aider --yes-always --no-auto-commits --message",
    authLabel: "API keys / Config",
    isolationSummary: "Broker owns Git commits & Draft PRs · --dry-run on read-only mode",
    binary: "aider",
    aliases: "—",
    featured: false,
    yamlSnippet: `aider:
  command: "aider"
  authMode: api-key
  sandboxMode: workspace-write`,
  },
  {
    id: "goose",
    cliInvocation: "goose run --no-session --text",
    authLabel: "Multi-provider",
    isolationSummary: "Sessionless CI execution · Output scrubbed by RedactingWriter",
    binary: "goose",
    aliases: "goose-cli",
    featured: false,
    yamlSnippet: `goose:
  command: "goose"
  authMode: api-key
  sandboxMode: workspace-write`,
  },
  {
    id: "amp",
    cliInvocation: "amp -x",
    authLabel: "Amp subscription",
    isolationSummary: "Headless execute mode · Direct argv invocation with scrubbed env",
    binary: "amp",
    aliases: "ampcode",
    featured: false,
    yamlSnippet: `amp:
  command: "amp"
  authMode: subscription
  sandboxMode: workspace-write`,
  },
  {
    id: "cline",
    cliInvocation: "cline --auto-approve",
    authLabel: "Provider / Config",
    isolationSummary: "Maps read-only -> --plan and workspace-write -> --auto-approve",
    binary: "cline",
    aliases: "cline-cli",
    featured: false,
    yamlSnippet: `cline:
  command: "cline"
  authMode: api-key
  sandboxMode: workspace-write`,
  },
  {
    id: "cursor",
    cliInvocation: "agent -p --output-format text",
    authLabel: "Cursor subscription",
    isolationSummary: "Maps read-only -> --mode plan and danger-full-access -> --force",
    binary: "agent",
    aliases: "cursor-agent",
    featured: false,
    yamlSnippet: `cursor:
  command: "agent"
  authMode: subscription
  sandboxMode: workspace-write`,
  },
  {
    id: "copilot",
    cliInvocation: "copilot --allow-all-tools -p",
    authLabel: "Copilot subscription",
    isolationSummary: "Uses GitHub Copilot subscription auth under isolated osf-agent HOME",
    binary: "copilot",
    aliases: "copilot-cli, github-copilot",
    featured: false,
    yamlSnippet: `copilot:
  command: "copilot"
  authMode: subscription
  sandboxMode: workspace-write`,
  },
  {
    id: "custom",
    cliInvocation: "adapter: custom",
    authLabel: "Any CLI via args & stdin/arg",
    isolationSummary: "Zero-shell argv expansion: {{prompt}}, {{workdir}}, {{model}}, {{skillsDir}}, {{summaryFile}}",
    binary: "<command>",
    aliases: "generic",
    featured: true,
    yamlSnippet: `my-agent:
  adapter: custom
  command: "/usr/local/bin/my-cli"
  authMode: subscription
  sandboxMode: workspace-write
  args: ["run", "--cwd", "{{workdir}}", "--prompt", "{{prompt}}"]
  promptMode: arg`,
  },
];

export type LogFilter = "all" | "webhook" | "cron" | "rejected";

export interface DashboardLogRow {
  sourceTag: string;
  target: string;
  detail: string;
  outcome: "CRON" | "DISPATCHED" | "REJECTED";
  timeUtc: string;
  category: "webhook" | "cron" | "rejected";
}

export const DASHBOARD_LOGS: DashboardLogRow[] = [
  {
    sourceTag: "WEEKDAY-MORNING",
    target: "nightly-deps · myorg/api-core",
    detail: "0 6 * * 1-5 UTC trigger · id:cron:nightly-d",
    outcome: "CRON",
    timeUtc: "16:43:10 UTC",
    category: "cron",
  },
  {
    sourceTag: "GITHUB",
    target: "fix-issue · myorg/my-app",
    detail: "issue_labeled (autopilot) #87 · id:9f2a4c8d",
    outcome: "DISPATCHED",
    timeUtc: "16:41:02 UTC",
    category: "webhook",
  },
  {
    sourceTag: "SENTRY",
    target: "sentry",
    detail: "invalid_auth (bad HMAC signature) · id:bad-sig-0412",
    outcome: "REJECTED",
    timeUtc: "16:15:18 UTC",
    category: "rejected",
  },
];

export type HowItWorksStage = "trigger" | "dispatch" | "implement";

export interface HowItWorksSpec {
  filePath: string;
  laneLabel: string;
  summary: string;
  snippet: string;
}

export const HOW_IT_WORKS_SPECS: Record<HowItWorksStage, HowItWorksSpec> = {
  trigger: {
    filePath: "triggers/github.yaml",
    laneLabel: "01 · TRIGGER · CLOUDFLARE EDGE",
    summary:
      "Verified at the zero-secret Cloudflare edge. Only HMAC verification secrets live in Cloudflare; no repo tokens or vault keys touch the edge.",
    snippet: `type: webhook
provider: github
enabled: true
description: "GitHub App webhook ingress on Cloudflare (/webhooks/github)"
auth:
  type: hmac-sha256
  secretBinding: GITHUB_WEBHOOK_SECRET`,
  },
  dispatch: {
    filePath: "automations/fix-issue.md",
    laneLabel: "02 · DISPATCH · GITHUB ACTIONS",
    summary:
      "Signed commits on main govern which actors and repos can run. GitHub Actions validates the manifest, gates approvals, and dispatches reference-only inputs.",
    snippet: `---
enabled: true
project: my-app
runtime: local
harness: codex
concurrency: queue
timeout: 30m
triggers:
  - name: github
    event: issue_labeled
    label: "autopilot"
  - manual
---
Investigate the requested issue in \`myorg/my-app\`, implement a minimal verified fix,
run all relevant tests and checks, and open a draft pull request on a \`factory/*\` branch.`,
  },
  implement: {
    filePath: "runtimes/local.yaml",
    laneLabel: "03 · IMPLEMENT · ISOLATED LINUX VM",
    summary:
      "The privileged broker resolves scoped secrets on the VM, drops to nologin osf-agent to run your CLI subscription, scrubs logs, and opens a Draft PR.",
    snippet: `description: Local isolated Linux VM runtime (OrbStack / Lima)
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
projects: [my-app]`,
  },
};
