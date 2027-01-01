import type { IngressGuardDO } from "./guard-do.js";

export type ConcurrencyMode = "queue" | "cancel" | "ignore";

export type WebhookProvider = "generic" | "github";

export type GitHubEventKind =
  | "issue_labeled"
  | "issue_comment_created"
  | "pr_review_submitted"
  | "push";

export interface ManifestWebhookAuth {
  type: "hmac-sha256" | "bearer";
  secretBinding: string;
  signatureHeader?: string;
  signaturePrefix?: string;
  authHeader?: string;
}

export interface ManifestWebhook {
  id: string;
  provider: WebhookProvider;
  auth: ManifestWebhookAuth;
  deliveryIdHeader?: string;
  eventHeader?: string;
  eventField?: string;
  externalIdField?: string;
  rateLimitPerHour?: number;
}

export interface ManifestTrigger {
  type: "cron" | "webhook" | "manual";
  name?: string;
  source?: string;
  cron?: string;
  event?: string;
  label?: string;
}

export interface ManifestRetry {
  maxAttempts?: number;
  cooldownMs?: number;
  circuitBreakerThreshold?: number;
}

export interface ManifestAutomation {
  id: string;
  enabled: boolean;
  project: string;
  repo: string;
  runtime: string;
  harness: string;
  concurrency: ConcurrencyMode;
  timeout: string;
  approvalEnvironment?: string;
  trustCloudflareHmac?: boolean;
  retry?: ManifestRetry;
  stateEnabled?: boolean;
  triggers: ManifestTrigger[];
}

export interface ManifestRoute {
  automationId: string;
  project: string;
  repo: string;
  source: string;
  provider: WebhookProvider;
  event?: string;
  label?: string;
  runtime: string;
  concurrency: ConcurrencyMode;
  retry?: ManifestRetry;
}

export interface ManifestCron {
  automationId: string;
  project: string;
  repo: string;
  cron: string;
  triggerName?: string;
  runtime: string;
  concurrency: ConcurrencyMode;
  retry?: ManifestRetry;
}

export interface ManifestTriggerDef {
  id: string;
  type: "webhook" | "cron";
  enabled: boolean;
  description?: string;
  provider?: WebhookProvider;
  authType?: "hmac-sha256" | "bearer";
  secretBinding?: string;
  cron?: string;
  rateLimitPerHour?: number;
}

export interface ManifestRuntimeHarness {
  name: string;
  authMode: "subscription" | "api-key" | string;
}

export interface ManifestRuntime {
  name: string;
  description?: string;
  location: "local" | "remote" | string;
  os: "linux" | "macos" | string;
  arch: "arm64" | "x86_64" | string;
  slots: number;
  isolation: "vm" | "container" | "dedicated-user" | string;
  runnerLabels: string[];
  harnesses: ManifestRuntimeHarness[];
  projects: string[];
}

export interface ManifestProject {
  id: string;
  repo: string;
  defaultRuntime: string;
  secretCount: number;
}

export interface ManifestInventory {
  secretProvidersCount: number;
  secretProviderTypes: string[];
  projectSecretsCount: number;
  artifactStoresCount?: number;
  artifactStoreTypes?: string[];
  globalSkills: string[];
  allowedActorsCount: number;
}

export interface Manifest {
  schemaVersion: string;
  factoryName: string;
  specSha256?: string;
  allowedActorIds: number[];
  webhooks?: ManifestWebhook[];
  triggers?: ManifestTriggerDef[];
  runtimes?: ManifestRuntime[];
  projects?: ManifestProject[];
  inventory?: ManifestInventory;
  routes: ManifestRoute[];
  cronJobs: ManifestCron[];
  automations?: ManifestAutomation[];
}

export interface NormalizedGitHubEvent {
  deliveryId: string;
  repo: string;
  event: GitHubEventKind;
  label?: string;
  itemNumber: number;
  actorId: number;
  isExternalFork: boolean;
}

export interface WorkflowDispatchInputs {
  automationId: string;
  repo: string;
  triggerType: "webhook" | "cron" | "manual";
  webhookSource: string;
  event: string;
  label: string;
  externalId: string;
  actorId: string;
  itemNumber: string;
  deliveryId: string;
}

export interface GuardDecision {
  allowed: boolean;
  reason?: "duplicate" | "rate_limited";
  count?: number;
}

export type IngressEventKind =
  | "webhook_dispatched"
  | "webhook_duplicate"
  | "webhook_rate_limited"
  | "webhook_rejected"
  | "webhook_ignored"
  | "webhook_blocked_guard"
  | "cron_dispatched"
  | "cron_blocked_guard"
  | "receipt_recorded"
  | "circuit_reset";

export interface WorkItemGuardDecision {
  allowed: boolean;
  reason?: "circuit_open" | "cooldown" | "max_attempts";
  attempts: number;
  consecutiveFailures: number;
  cooldownUntil?: number;
}

export interface WorkItemState {
  itemKey: string;
  automationId: string;
  repo: string;
  attempts: number;
  consecutiveFailures: number;
  cooldownUntil: number;
  circuitOpen: boolean;
  prNumber: number;
  lastReceiptSha: string;
  lastOutcome: string;
  updatedAt: number;
}

export type ReceiptOutcome = "success" | "failure" | "check_failed" | "review_rejected";

export interface ReceiptSummaryInput {
  automationId: string;
  repo: string;
  itemKey: string;
  harness: string;
  outcome: ReceiptOutcome;
  checksPassed: number;
  checksFailed: number;
  reviewVerdict: string;
  durationMs: number;
  prNumber: number;
  receiptSha256: string;
}

export interface ReceiptSummary extends ReceiptSummaryInput {
  id: number;
  ts: number;
}

export interface OperationalState {
  workItems: WorkItemState[];
  recentReceipts: ReceiptSummary[];
  openCircuits: number;
}

export interface IngressEvent {
  id: number;
  ts: number;
  kind: IngressEventKind;
  source?: string;
  deliveryId?: string;
  automationId: string;
  repo: string;
  detail: string;
}

export interface IngressStats {
  totalDispatched: number;
  totalDuplicates: number;
  totalRateLimited: number;
  totalRejected: number;
  totalIgnored: number;
  totalCronDispatched: number;
  recentEvents: IngressEvent[];
}

export interface ScheduledRunItem {
  automationId: string;
  project: string;
  repo: string;
  runtime: string;
  cron: string;
  scheduledAt: string;
}

export interface GitHubWorkflowRunSummary {
  id: number;
  runNumber: number;
  title: string;
  automationId?: string;
  repo?: string;
  itemNumber?: number;
  triggerType?: string;
  status: string;
  conclusion: string | null;
  createdAt: string;
  updatedAt: string;
  durationSec: number;
  htmlUrl: string;
}

export interface GitHubRunnerSummary {
  id: number;
  name: string;
  os: string;
  status: "online" | "offline" | string;
  busy: boolean;
  labels: string[];
}

export type RunnerFetchResult =
  | { status: "ok"; runners: GitHubRunnerSummary[] }
  | { status: "permission_required"; error: string }
  | { status: "unavailable"; error: string };

export type RuntimeHealthStatus = "online" | "busy" | "offline" | "unknown";

export interface RuntimeOverviewItem extends ManifestRuntime {
  status: RuntimeHealthStatus;
  runnersTotal: number;
  runnersOnline: number;
  runnersBusy: number;
  matchedRunners: Array<{ name: string; status: string; busy: boolean }>;
}

export interface TriggerOverviewItem extends ManifestTriggerDef {
  routePath?: string;
  secretBound?: boolean;
  usedByAutomations: number;
  nextScheduledAt?: string;
}

export interface AutomationOverviewItem extends ManifestAutomation {
  nextScheduledAt?: string;
  lastRun?: GitHubWorkflowRunSummary;
}

export interface OverviewResponse {
  generatedAt: string;
  schemaVersion: string;
  factoryName: string;
  specSha256?: string;
  controlRepo: string;
  operatorEmail: string;
  counts: {
    automationsTotal: number;
    automationsEnabled: number;
    scheduledNext24h: number;
    activeRuns: number;
    waitingApprovalRuns: number;
    recentRuns: number;
    runtimesTotal: number;
    runtimesOnline: number;
    runtimesBusy: number;
    runtimesOffline: number;
    triggersTotal: number;
    triggersEnabled: number;
    webhooksTotal: number;
    cronsTotal: number;
    projectsTotal: number;
    secretProvidersTotal: number;
    projectSecretsTotal: number;
    globalSkillsTotal: number;
    allowedActorsTotal: number;
    openCircuits: number;
  };
  runtimes: RuntimeOverviewItem[];
  runnerStatusSource: "github" | "permission_required" | "unavailable";
  runnerStatusHint?: string;
  triggers: TriggerOverviewItem[];
  projects: ManifestProject[];
  inventory: ManifestInventory;
  automations: AutomationOverviewItem[];
  scheduledNext24h: ScheduledRunItem[];
  recentRuns: GitHubWorkflowRunSummary[];
  ingress: IngressStats;
  operational: OperationalState;
  githubError?: string;
}

export interface AccessIdentity {
  email: string;
  sub: string;
}

export interface Env {
  INGRESS_GUARD: DurableObjectNamespace<IngressGuardDO>;
  GITHUB_WEBHOOK_SECRET: string;
  GITHUB_DISPATCH_TOKEN: string;
  RECEIPT_CALLBACK_SECRET?: string;
  CONTROL_REPO: string;
  GITHUB_API_URL?: string;
  RATE_LIMIT_MAX_PER_HOUR?: string;
  DASHBOARD_ENABLED?: string;
  DASHBOARD_HOST?: string;
  WEBHOOK_HOST?: string;
  ACCESS_TEAM_DOMAIN?: string;
  ACCESS_AUD?: string;
  DASHBOARD_DEV_BYPASS_ACCESS?: string;
  DRY_RUN_DISPATCH?: string;
  [key: string]: unknown;
}
