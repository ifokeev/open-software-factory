import rawManifest from "./manifest.json" with { type: "json" };
import { verifyCloudflareAccessJWT } from "./access.js";
import { matchesCronUTC, upcomingCronRunsUTC, utcMinuteKey } from "./cron.js";
import { PayloadTooLargeError, readBoundedBody, verifyGitHubSignature } from "./crypto.js";
import { renderDashboardHTML } from "./dashboard.js";
import { dispatchWorkflow, fetchRecentWorkflowRuns, matchRoutes, normalizeGitHubWebhook } from "./github.js";
import { IngressGuardDO } from "./guard-do.js";
import type {
  AutomationOverviewItem,
  Env,
  GitHubWorkflowRunSummary,
  IngressEventKind,
  IngressStats,
  Manifest,
  ManifestAutomation,
  OverviewResponse,
} from "./types.js";

export { IngressGuardDO };

const MAX_WEBHOOK_BYTES = 1024 * 1024; // 1 MiB
const ONE_HOUR_MS = 60 * 60 * 1000;
const DEFAULT_MAX_PER_HOUR = 60;
const EMPTY_STATS: IngressStats = {
  totalDispatched: 0,
  totalDuplicates: 0,
  totalRateLimited: 0,
  totalCronDispatched: 0,
  recentEvents: [],
};

export interface WorkerDeps {
  manifest?: Manifest;
  fetchImpl?: typeof fetch;
  now?: () => number;
}

function logEvent(fields: Record<string, unknown>): void {
  console.log(JSON.stringify({ ts: new Date().toISOString(), ...fields }));
}

function normalizeHostname(raw?: string): string {
  const trimmed = (raw ?? "").trim().toLowerCase();
  if (!trimmed) return "";
  const noScheme = trimmed.replace(/^https?:\/\//, "");
  const hostOnly = noScheme.split("/")[0]?.split(":")[0] ?? "";
  return hostOnly;
}

function isDashboardHostAllowed(reqHost: string, env: Pick<Env, "DASHBOARD_HOST" | "WEBHOOK_HOST">): boolean {
  const dashHost = normalizeHostname(env.DASHBOARD_HOST);
  const hookHost = normalizeHostname(env.WEBHOOK_HOST);
  if (dashHost && reqHost !== dashHost) {
    return false;
  }
  if (hookHost && reqHost === hookHost && hookHost !== dashHost) {
    return false;
  }
  return true;
}

function isWebhookHostAllowed(reqHost: string, env: Pick<Env, "DASHBOARD_HOST" | "WEBHOOK_HOST">): boolean {
  const hookHost = normalizeHostname(env.WEBHOOK_HOST);
  const dashHost = normalizeHostname(env.DASHBOARD_HOST);
  if (hookHost && reqHost !== hookHost) {
    return false;
  }
  if (dashHost && reqHost === dashHost && dashHost !== hookHost) {
    return false;
  }
  return true;
}

function jsonResponse(body: unknown, status = 200, extraHeaders: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ...extraHeaders },
  });
}

async function recordGlobalEvent(
  env: Env,
  nowMs: number,
  kind: IngressEventKind,
  automationId: string,
  repo: string,
  detail: string,
): Promise<void> {
  try {
    const statsGuard = env.INGRESS_GUARD.getByName("stats:global");
    if (typeof statsGuard.recordEvent === "function") {
      await statsGuard.recordEvent(nowMs, kind, automationId, repo, detail);
    }
  } catch {
    // Non-fatal observability write.
  }
}

function deriveAutomationsFromManifest(manifest: Manifest): ManifestAutomation[] {
  if (Array.isArray(manifest.automations) && manifest.automations.length > 0) {
    return manifest.automations;
  }
  const byId = new Map<string, ManifestAutomation>();
  for (const r of manifest.routes) {
    const existing = byId.get(r.automationId) ?? {
      id: r.automationId,
      enabled: true,
      project: r.project,
      repo: r.repo,
      runtime: r.runtime,
      harness: "codex",
      concurrency: r.concurrency,
      timeout: "30m",
      triggers: [],
    };
    existing.triggers.push({ type: "github", event: r.event, ...(r.label ? { label: r.label } : {}) });
    byId.set(r.automationId, existing);
  }
  for (const c of manifest.cronJobs) {
    const existing = byId.get(c.automationId) ?? {
      id: c.automationId,
      enabled: true,
      project: c.project,
      repo: c.repo,
      runtime: c.runtime,
      harness: "codex",
      concurrency: c.concurrency,
      timeout: "30m",
      triggers: [],
    };
    existing.triggers.push({ type: "cron", cron: c.cron });
    byId.set(c.automationId, existing);
  }
  return Array.from(byId.values()).sort((a, b) => a.id.localeCompare(b.id));
}

export function createWorker(deps: WorkerDeps = {}): ExportedHandler<Env> {
  const manifest = deps.manifest ?? (rawManifest as Manifest);
  const fetchImpl = deps.fetchImpl ?? fetch;
  const nowFn = deps.now ?? Date.now;

  return {
    async fetch(request: Request, env: Env): Promise<Response> {
      const url = new URL(request.url);

      if (request.method === "GET" && url.pathname === "/healthz") {
        return jsonResponse({
          ok: true,
          schemaVersion: manifest.schemaVersion,
          factoryName: manifest.factoryName,
          routes: manifest.routes.length,
          cronJobs: manifest.cronJobs.length,
        });
      }

      if (request.method === "GET" && (url.pathname === "/" || url.pathname === "/api/overview")) {
        if (env.DASHBOARD_ENABLED !== "true" || !isDashboardHostAllowed(url.hostname.toLowerCase(), env)) {
          return jsonResponse({ error: "Not found" }, 404);
        }

        const auth = await verifyCloudflareAccessJWT(request, env, { fetchImpl, now: nowFn });
        if (!auth.ok) {
          return jsonResponse({ error: auth.error }, auth.status, { "Cache-Control": "no-store" });
        }

        if (url.pathname === "/") {
          return new Response(
            renderDashboardHTML(manifest.factoryName, env.CONTROL_REPO, auth.identity.email),
            {
              status: 200,
              headers: {
                "Content-Type": "text/html; charset=utf-8",
                "Cache-Control": "no-store",
                "X-Frame-Options": "DENY",
                "X-Content-Type-Options": "nosniff",
                "Referrer-Policy": "no-referrer",
                "Content-Security-Policy":
                  "default-src 'none'; img-src 'self' data:; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'",
              },
            },
          );
        }

        const nowMs = nowFn();
        const nowDate = new Date(nowMs);
        const scheduledNext24h = upcomingCronRunsUTC(manifest.cronJobs, nowDate, 24, 100);

        let recentRuns: GitHubWorkflowRunSummary[] = [];
        let githubError: string | undefined;
        try {
          recentRuns = await fetchRecentWorkflowRuns(env, 30, fetchImpl);
        } catch (err) {
          githubError = err instanceof Error ? err.message : String(err);
        }

        let ingress: IngressStats = EMPTY_STATS;
        try {
          const statsGuard = env.INGRESS_GUARD.getByName("stats:global");
          if (typeof statsGuard.getStats === "function") {
            ingress = await statsGuard.getStats(25);
          }
        } catch {
          // Return empty ingress stats if DO read fails.
        }

        const nextByAuto = new Map<string, string>();
        for (const s of scheduledNext24h) {
          if (!nextByAuto.has(s.automationId)) {
            nextByAuto.set(s.automationId, s.scheduledAt);
          }
        }

        let activeRuns = 0;
        let waitingApprovalRuns = 0;
        const lastRunByAuto = new Map<string, GitHubWorkflowRunSummary>();
        for (const r of recentRuns) {
          if (r.status === "in_progress" || r.status === "queued" || r.status === "requested") {
            activeRuns++;
          } else if (r.status === "waiting") {
            waitingApprovalRuns++;
          }
          if (r.automationId && !lastRunByAuto.has(r.automationId)) {
            lastRunByAuto.set(r.automationId, r);
          }
        }

        const baseAutomations = deriveAutomationsFromManifest(manifest);
        const automations: AutomationOverviewItem[] = baseAutomations.map((a) => ({
          ...a,
          nextScheduledAt: nextByAuto.get(a.id),
          lastRun: lastRunByAuto.get(a.id),
        }));

        const overview: OverviewResponse = {
          generatedAt: nowDate.toISOString(),
          schemaVersion: manifest.schemaVersion,
          factoryName: manifest.factoryName,
          controlRepo: env.CONTROL_REPO,
          operatorEmail: auth.identity.email,
          counts: {
            automationsTotal: automations.length,
            automationsEnabled: automations.filter((a) => a.enabled).length,
            scheduledNext24h: scheduledNext24h.length,
            activeRuns,
            waitingApprovalRuns,
            recentRuns: recentRuns.length,
          },
          automations,
          scheduledNext24h,
          recentRuns,
          ingress,
          ...(githubError ? { githubError } : {}),
        };

        return jsonResponse(overview, 200, { "Cache-Control": "no-store" });
      }

      if (request.method !== "POST" || url.pathname !== "/webhooks/github") {
        return jsonResponse({ error: "Not found" }, 404);
      }

      if (!isWebhookHostAllowed(url.hostname.toLowerCase(), env)) {
        return jsonResponse({ error: "Not found" }, 404);
      }

      let bodyBytes: Uint8Array;
      try {
        bodyBytes = await readBoundedBody(request, MAX_WEBHOOK_BYTES);
      } catch (err) {
        if (err instanceof PayloadTooLargeError) {
          return jsonResponse({ error: "Payload too large" }, 413);
        }
        return jsonResponse({ error: "Failed to read request body" }, 400);
      }

      const sigHeader = request.headers.get("X-Hub-Signature-256");
      const sigOK = await verifyGitHubSignature(env.GITHUB_WEBHOOK_SECRET, bodyBytes, sigHeader);
      if (!sigOK) {
        logEvent({ event: "webhook_rejected", reason: "invalid_signature" });
        return jsonResponse({ error: "Invalid webhook signature" }, 401);
      }

      const deliveryId = request.headers.get("X-GitHub-Delivery");
      if (!deliveryId) {
        return jsonResponse({ error: "Missing X-GitHub-Delivery header" }, 400);
      }

      let payload: unknown;
      try {
        payload = JSON.parse(new TextDecoder().decode(bodyBytes));
      } catch {
        return jsonResponse({ error: "Invalid JSON payload" }, 400);
      }

      const ghEvent = request.headers.get("X-GitHub-Event");
      const normalized = normalizeGitHubWebhook(ghEvent, deliveryId, payload);
      if (!normalized) {
        return jsonResponse({ status: "ignored", reason: "irrelevant_event" }, 200);
      }

      if (normalized.isExternalFork) {
        logEvent({
          event: "webhook_ignored",
          reason: "external_fork",
          repo: normalized.repo,
          deliveryId,
        });
        return jsonResponse({ status: "ignored", reason: "external_fork" }, 200);
      }

      if (!manifest.allowedActorIds.includes(normalized.actorId)) {
        logEvent({
          event: "webhook_ignored",
          reason: "actor_not_allowed",
          repo: normalized.repo,
          actorId: normalized.actorId,
          deliveryId,
        });
        return jsonResponse({ status: "ignored", reason: "actor_not_allowed" }, 200);
      }

      const routes = matchRoutes(manifest, normalized);
      if (routes.length === 0) {
        return jsonResponse({ status: "ignored", reason: "no_matching_route" }, 200);
      }

      const parsedLimit = Number(env.RATE_LIMIT_MAX_PER_HOUR ?? DEFAULT_MAX_PER_HOUR);
      const maxPerHour = Number.isFinite(parsedLimit) && parsedLimit > 0 ? parsedLimit : DEFAULT_MAX_PER_HOUR;
      const nowMs = nowFn();

      const dispatched: string[] = [];
      for (const route of routes) {
        const guard = env.INGRESS_GUARD.getByName(`project:${route.project}`);
        const guardKey = `${deliveryId}:${route.automationId}`;
        const decision = await guard.checkAndRecordWebhook(guardKey, nowMs, maxPerHour, ONE_HOUR_MS);
        if (!decision.allowed) {
          if (decision.reason === "rate_limited") {
            await recordGlobalEvent(
              env,
              nowMs,
              "webhook_rate_limited",
              route.automationId,
              route.repo,
              `${normalized.event} rate-limited`,
            );
            logEvent({
              event: "webhook_rate_limited",
              project: route.project,
              automationId: route.automationId,
              deliveryId,
            });
            return jsonResponse({ status: "rate_limited", project: route.project }, 429);
          }
          await recordGlobalEvent(
            env,
            nowMs,
            "webhook_duplicate",
            route.automationId,
            route.repo,
            `deduped delivery ${deliveryId}`,
          );
          return jsonResponse({ status: "ignored", reason: "duplicate" }, 200);
        }

        // Dispatch strictly reference pointers (never prompt text or issue body).
        await dispatchWorkflow(
          env,
          {
            automationId: route.automationId,
            repo: route.repo,
            triggerType: "github",
            event: normalized.event,
            label: normalized.label ?? "",
            actorId: String(normalized.actorId),
            itemNumber: String(normalized.itemNumber),
            deliveryId,
          },
          fetchImpl,
        );
        await recordGlobalEvent(
          env,
          nowMs,
          "webhook_dispatched",
          route.automationId,
          route.repo,
          `${normalized.event}${normalized.itemNumber ? ` #${normalized.itemNumber}` : ""}`,
        );
        dispatched.push(route.automationId);
        logEvent({
          event: "workflow_dispatched",
          triggerType: "github",
          automationId: route.automationId,
          repo: route.repo,
          actorId: normalized.actorId,
          itemNumber: normalized.itemNumber,
          deliveryId,
        });
      }

      return jsonResponse({ status: "dispatched", dispatched }, 202);
    },

    async scheduled(controller: ScheduledController, env: Env): Promise<void> {
      const fireDate = new Date(controller.scheduledTime);
      const minuteKey = utcMinuteKey(fireDate);
      const nowMs = fireDate.getTime();
      const defaultActorId = String(manifest.allowedActorIds[0] ?? 0);

      for (const job of manifest.cronJobs) {
        if (!matchesCronUTC(job.cron, fireDate)) {
          continue;
        }
        const guard = env.INGRESS_GUARD.getByName(`cron:${job.automationId}`);
        const decision = await guard.checkAndRecordCronTick(minuteKey, nowMs);
        if (!decision.allowed) {
          continue;
        }

        const deliveryId = `cron:${job.automationId}:${minuteKey}`;
        await dispatchWorkflow(
          env,
          {
            automationId: job.automationId,
            repo: job.repo,
            triggerType: "cron",
            event: "",
            label: "",
            actorId: defaultActorId,
            itemNumber: "0",
            deliveryId,
          },
          fetchImpl,
        );
        await recordGlobalEvent(
          env,
          nowMs,
          "cron_dispatched",
          job.automationId,
          job.repo,
          `cron ${job.cron} (${minuteKey})`,
        );
        logEvent({
          event: "workflow_dispatched",
          triggerType: "cron",
          automationId: job.automationId,
          repo: job.repo,
          minuteKey,
          deliveryId,
        });
      }
    },
  };
}

export default createWorker();
