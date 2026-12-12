import type { IngressGuardDO } from "./guard-do.js";

export type ConcurrencyMode = "queue" | "cancel" | "ignore";

export type GitHubEventKind =
  | "issue_labeled"
  | "issue_comment_created"
  | "pr_review_submitted"
  | "push";

export interface ManifestTrigger {
  type: "cron" | "github" | "manual";
  cron?: string;
  event?: GitHubEventKind;
  label?: string;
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
  triggers: ManifestTrigger[];
}

export interface ManifestRoute {
  automationId: string;
  project: string;
  repo: string;
  event: GitHubEventKind;
  label?: string;
  runtime: string;
  concurrency: ConcurrencyMode;
}

export interface ManifestCron {
  automationId: string;
  project: string;
  repo: string;
  cron: string;
  runtime: string;
  concurrency: ConcurrencyMode;
}

export interface Manifest {
  schemaVersion: string;
  factoryName: string;
  allowedActorIds: number[];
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
  triggerType: "github" | "cron" | "manual";
  event: string;
  label: string;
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
  | "cron_dispatched";

export interface IngressEvent {
  id: number;
  ts: number;
  kind: IngressEventKind;
  automationId: string;
  repo: string;
  detail: string;
}

export interface IngressStats {
  totalDispatched: number;
  totalDuplicates: number;
  totalRateLimited: number;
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

export interface AutomationOverviewItem extends ManifestAutomation {
  nextScheduledAt?: string;
  lastRun?: GitHubWorkflowRunSummary;
}

export interface OverviewResponse {
  generatedAt: string;
  schemaVersion: string;
  factoryName: string;
  controlRepo: string;
  operatorEmail: string;
  counts: {
    automationsTotal: number;
    automationsEnabled: number;
    scheduledNext24h: number;
    activeRuns: number;
    waitingApprovalRuns: number;
    recentRuns: number;
  };
  automations: AutomationOverviewItem[];
  scheduledNext24h: ScheduledRunItem[];
  recentRuns: GitHubWorkflowRunSummary[];
  ingress: IngressStats;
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
  CONTROL_REPO: string;
  GITHUB_API_URL?: string;
  RATE_LIMIT_MAX_PER_HOUR?: string;
  DASHBOARD_ENABLED?: string;
  DASHBOARD_HOST?: string;
  WEBHOOK_HOST?: string;
  ACCESS_TEAM_DOMAIN?: string;
  ACCESS_AUD?: string;
  DASHBOARD_DEV_BYPASS_ACCESS?: string;
}
