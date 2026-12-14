import type {
  Env,
  GitHubRunnerSummary,
  GitHubWorkflowRunSummary,
  Manifest,
  ManifestRoute,
  ManifestRuntime,
  NormalizedGitHubEvent,
  RunnerFetchResult,
  RuntimeHealthStatus,
  RuntimeOverviewItem,
  WorkflowDispatchInputs,
} from "./types.js";

interface RawWebhookPayload {
  action?: string;
  repository?: {
    full_name?: string;
  };
  sender?: {
    id?: number;
  };
  label?: {
    name?: string;
  };
  issue?: {
    number?: number;
  };
  comment?: {
    user?: {
      id?: number;
    };
  };
  pull_request?: {
    number?: number;
    head?: {
      repo?: {
        full_name?: string;
        fork?: boolean;
      };
    };
  };
  review?: {
    user?: {
      id?: number;
    };
  };
}

const EXTERNAL_ID_RE = /^[a-zA-Z0-9._:/-]{1,128}$/;
const EVENT_TOKEN_RE = /^[a-zA-Z0-9._:-]{1,64}$/;

/**
 * Extracts and validates bounded reference values from arbitrary JSON webhooks (never raw prose).
 */
export function extractJsonString(payload: unknown, dottedPath?: string): string {
  if (!dottedPath || !payload || typeof payload !== "object") {
    return "";
  }
  let cur: unknown = payload;
  for (const part of dottedPath.split(".")) {
    if (!cur || typeof cur !== "object" || Array.isArray(cur)) {
      return "";
    }
    cur = (cur as Record<string, unknown>)[part];
  }
  if (typeof cur === "string") {
    return cur.trim();
  }
  if (typeof cur === "number" && Number.isFinite(cur)) {
    return String(cur);
  }
  return "";
}

export function sanitizeEventToken(raw: string): string {
  const trimmed = raw.trim();
  return EVENT_TOKEN_RE.test(trimmed) ? trimmed : "";
}

export function sanitizeExternalId(raw: string): string {
  const trimmed = raw.trim();
  return EXTERNAL_ID_RE.test(trimmed) ? trimmed : "";
}

/**
 * Collapses GitHub webhook delivery headers and JSON action payloads into strict reference pointers.
 * Never extracts prompt bodies, comment text, or secrets.
 */
export function normalizeGitHubWebhook(
  eventHeader: string | null,
  deliveryId: string | null,
  payload: unknown,
): NormalizedGitHubEvent | null {
  if (!eventHeader || !deliveryId || !payload || typeof payload !== "object") {
    return null;
  }

  const body = payload as RawWebhookPayload;
  const repo = body.repository?.full_name;
  const senderId = body.sender?.id;
  if (!repo || typeof senderId !== "number" || senderId <= 0) {
    return null;
  }

  switch (eventHeader) {
    case "issues": {
      if (body.action !== "labeled" || typeof body.issue?.number !== "number") {
        return null;
      }
      return {
        deliveryId,
        repo,
        event: "issue_labeled",
        label: body.label?.name ?? "",
        itemNumber: body.issue.number,
        actorId: senderId,
        isExternalFork: false,
      };
    }

    case "issue_comment": {
      if (body.action !== "created" || typeof body.issue?.number !== "number") {
        return null;
      }
      const actorId = typeof body.comment?.user?.id === "number" ? body.comment.user.id : senderId;
      return {
        deliveryId,
        repo,
        event: "issue_comment_created",
        itemNumber: body.issue.number,
        actorId,
        isExternalFork: false,
      };
    }

    case "pull_request_review": {
      if (body.action !== "submitted" || typeof body.pull_request?.number !== "number") {
        return null;
      }
      const headRepo = body.pull_request.head?.repo;
      const isExternalFork =
        headRepo?.fork === true ||
        (typeof headRepo?.full_name === "string" &&
          headRepo.full_name.toLowerCase() !== repo.toLowerCase());
      const actorId = typeof body.review?.user?.id === "number" ? body.review.user.id : senderId;
      return {
        deliveryId,
        repo,
        event: "pr_review_submitted",
        itemNumber: body.pull_request.number,
        actorId,
        isExternalFork,
      };
    }

    case "push": {
      return {
        deliveryId,
        repo,
        event: "push",
        itemNumber: 0,
        actorId: senderId,
        isExternalFork: false,
      };
    }

    default:
      return null;
  }
}

export function matchGitHubRoutes(
  manifest: Manifest,
  source: string,
  ev: NormalizedGitHubEvent,
): ManifestRoute[] {
  return manifest.routes.filter((route) => {
    if (route.source !== source || route.provider !== "github") return false;
    if (route.repo !== ev.repo) return false;
    if ((route.event ?? "") !== ev.event) return false;
    if (route.label && route.label !== (ev.label ?? "")) return false;
    return true;
  });
}

export function matchGenericRoutes(
  manifest: Manifest,
  source: string,
  eventName: string,
): ManifestRoute[] {
  return manifest.routes.filter((route) => {
    if (route.source !== source || route.provider !== "generic") return false;
    if (route.event && route.event !== eventName) return false;
    return true;
  });
}

export async function dispatchWorkflow(
  env: Pick<Env, "CONTROL_REPO" | "GITHUB_DISPATCH_TOKEN" | "GITHUB_API_URL">,
  inputs: WorkflowDispatchInputs,
  fetchImpl: typeof fetch = fetch,
): Promise<void> {
  const apiBase = (env.GITHUB_API_URL || "https://api.github.com").replace(/\/+$/, "");
  const [owner, repoName] = env.CONTROL_REPO.split("/");
  if (!owner || !repoName) {
    throw new Error(`Invalid CONTROL_REPO "${env.CONTROL_REPO}"`);
  }

  const url = `${apiBase}/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repoName)}/actions/workflows/factory-dispatch.yml/dispatches`;
  const resp = await fetchImpl(url, {
    method: "POST",
    headers: {
      Accept: "application/vnd.github+json",
      Authorization: `Bearer ${env.GITHUB_DISPATCH_TOKEN}`,
      "Content-Type": "application/json",
      "User-Agent": "open-software-factory-ingress/0.1",
      "X-GitHub-Api-Version": "2022-11-28",
    },
    body: JSON.stringify({
      ref: "main",
      inputs,
    }),
  });

  if (!resp.ok) {
    const errText = await resp.text().catch(() => "");
    throw new Error(`GitHub workflow_dispatch failed (${resp.status}): ${errText}`);
  }
}

const RUN_TITLE_RE = /^([^\s·]+)\s+·\s+([^\s(]+?)(?:\s+#(\d+))?\s+\((webhook|cron|manual)\)$/;

export function parseWorkflowRunTitle(title: string): {
  automationId?: string;
  repo?: string;
  itemNumber?: number;
  triggerType?: string;
} {
  const m = RUN_TITLE_RE.exec(title.trim());
  if (!m) {
    return {};
  }
  return {
    automationId: m[1],
    repo: m[2],
    itemNumber: m[3] ? Number(m[3]) : undefined,
    triggerType: m[4],
  };
}

interface RawWorkflowRun {
  id?: number;
  run_number?: number;
  name?: string;
  display_title?: string;
  status?: string;
  conclusion?: string | null;
  created_at?: string;
  updated_at?: string;
  run_started_at?: string;
  html_url?: string;
}

export async function fetchRecentWorkflowRuns(
  env: Pick<Env, "CONTROL_REPO" | "GITHUB_DISPATCH_TOKEN" | "GITHUB_API_URL">,
  limit = 30,
  fetchImpl: typeof fetch = fetch,
): Promise<GitHubWorkflowRunSummary[]> {
  const apiBase = (env.GITHUB_API_URL || "https://api.github.com").replace(/\/+$/, "");
  const [owner, repoName] = env.CONTROL_REPO.split("/");
  if (!owner || !repoName) {
    throw new Error(`Invalid CONTROL_REPO "${env.CONTROL_REPO}"`);
  }

  const perPage = Math.max(1, Math.min(limit, 50));
  const url = `${apiBase}/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repoName)}/actions/workflows/factory-dispatch.yml/runs?per_page=${perPage}`;
  const resp = await fetchImpl(url, {
    method: "GET",
    headers: {
      Accept: "application/vnd.github+json",
      Authorization: `Bearer ${env.GITHUB_DISPATCH_TOKEN}`,
      "User-Agent": "open-software-factory-ingress/0.1",
      "X-GitHub-Api-Version": "2022-11-28",
    },
  });

  if (!resp.ok) {
    const errText = await resp.text().catch(() => "");
    throw new Error(`GitHub workflow runs query failed (${resp.status}): ${errText}`);
  }

  const data = (await resp.json()) as { workflow_runs?: RawWorkflowRun[] };
  const rawRuns = Array.isArray(data.workflow_runs) ? data.workflow_runs : [];

  return rawRuns.map((r) => {
    const title = (r.display_title || r.name || "").trim();
    const parsed = parseWorkflowRunTitle(title);
    const createdAt = r.created_at || "";
    const updatedAt = r.updated_at || "";
    const startMs = Date.parse(r.run_started_at || createdAt);
    const endMs = Date.parse(updatedAt);
    const durationSec =
      Number.isFinite(startMs) && Number.isFinite(endMs) && endMs > startMs
        ? Math.floor((endMs - startMs) / 1000)
        : 0;

    return {
      id: Number(r.id ?? 0),
      runNumber: Number(r.run_number ?? 0),
      title,
      automationId: parsed.automationId,
      repo: parsed.repo,
      itemNumber: parsed.itemNumber,
      triggerType: parsed.triggerType,
      status: r.status || "unknown",
      conclusion: r.conclusion ?? null,
      createdAt,
      updatedAt,
      durationSec,
      htmlUrl: r.html_url || "",
    };
  });
}

interface RawGitHubRunner {
  id?: number;
  name?: string;
  os?: string;
  status?: string;
  busy?: boolean;
  labels?: Array<{ name?: string }>;
}

/**
 * Queries repository self-hosted runners on the private control repo.
 * Gracefully distinguishes 403/404 permission gaps (`Administration: Read-only`)
 * from transient availability errors so the dashboard fails safely without alarms.
 */
export async function fetchRepositoryRunners(
  env: Pick<Env, "CONTROL_REPO" | "GITHUB_DISPATCH_TOKEN" | "GITHUB_API_URL">,
  fetchImpl: typeof fetch = fetch,
): Promise<RunnerFetchResult> {
  const apiBase = (env.GITHUB_API_URL || "https://api.github.com").replace(/\/+$/, "");
  const [owner, repoName] = env.CONTROL_REPO.split("/");
  if (!owner || !repoName) {
    return { status: "unavailable", error: `Invalid CONTROL_REPO "${env.CONTROL_REPO}"` };
  }

  const url = `${apiBase}/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repoName)}/actions/runners?per_page=100`;
  try {
    const resp = await fetchImpl(url, {
      method: "GET",
      headers: {
        Accept: "application/vnd.github+json",
        Authorization: `Bearer ${env.GITHUB_DISPATCH_TOKEN}`,
        "User-Agent": "open-software-factory-ingress/0.1",
        "X-GitHub-Api-Version": "2022-11-28",
      },
    });

    if (resp.status === 403 || resp.status === 404) {
      const errText = await resp.text().catch(() => "");
      return {
        status: "permission_required",
        error: `HTTP ${resp.status}${errText ? `: ${errText}` : ""}`,
      };
    }

    if (!resp.ok) {
      const errText = await resp.text().catch(() => "");
      return {
        status: "unavailable",
        error: `GitHub runners query failed (${resp.status}): ${errText}`,
      };
    }

    const data = (await resp.json()) as { runners?: RawGitHubRunner[] };
    const rawRunners = Array.isArray(data.runners) ? data.runners : [];
    const runners: GitHubRunnerSummary[] = rawRunners.map((r) => ({
      id: Number(r.id ?? 0),
      name: String(r.name ?? ""),
      os: String(r.os ?? ""),
      status: String(r.status ?? "offline"),
      busy: Boolean(r.busy),
      labels: Array.isArray(r.labels)
        ? r.labels.map((l) => String(l?.name ?? "").trim()).filter(Boolean)
        : [],
    }));
    return { status: "ok", runners };
  } catch (err) {
    return {
      status: "unavailable",
      error: err instanceof Error ? err.message : String(err),
    };
  }
}

/**
 * Computes live runtime availability by subset-matching runtime.runnerLabels against
 * active GitHub Actions self-hosted runner labels.
 */
export function matchRuntimeStatus(
  runtime: ManifestRuntime,
  runnerResult: RunnerFetchResult,
): RuntimeOverviewItem {
  if (runnerResult.status !== "ok") {
    return {
      ...runtime,
      status: "unknown",
      runnersTotal: 0,
      runnersOnline: 0,
      runnersBusy: 0,
      matchedRunners: [],
    };
  }

  const requiredLabels = runtime.runnerLabels
    .map((l) => l.trim().toLowerCase())
    .filter(Boolean);

  const matched = runnerResult.runners.filter((runner) => {
    if (requiredLabels.length === 0) return false;
    const labelSet = new Set(runner.labels.map((l) => l.trim().toLowerCase()));
    return requiredLabels.every((req) => labelSet.has(req));
  });

  const onlineRunners = matched.filter((r) => r.status.toLowerCase() === "online");
  const busyRunners = onlineRunners.filter((r) => r.busy);

  let status: RuntimeHealthStatus = "offline";
  if (matched.length === 0 || onlineRunners.length === 0) {
    status = "offline";
  } else if (busyRunners.length === onlineRunners.length) {
    status = "busy";
  } else {
    status = "online";
  }

  return {
    ...runtime,
    status,
    runnersTotal: matched.length,
    runnersOnline: onlineRunners.length,
    runnersBusy: busyRunners.length,
    matchedRunners: matched.map((r) => ({
      name: r.name,
      status: r.status,
      busy: r.busy,
    })),
  };
}
