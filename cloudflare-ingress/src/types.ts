import type { IngressGuardDO } from "./guard-do.js";

export type ConcurrencyMode = "queue" | "cancel" | "ignore";

export type GitHubEventKind =
  | "issue_labeled"
  | "issue_comment_created"
  | "pr_review_submitted"
  | "push";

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

export interface Env {
  INGRESS_GUARD: DurableObjectNamespace<IngressGuardDO>;
  GITHUB_WEBHOOK_SECRET: string;
  GITHUB_DISPATCH_TOKEN: string;
  CONTROL_REPO: string;
  GITHUB_API_URL?: string;
  RATE_LIMIT_MAX_PER_HOUR?: string;
}
