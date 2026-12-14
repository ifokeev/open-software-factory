import rawManifest from "./manifest.json" with { type: "json" };
import { verifyCloudflareAccessJWT } from "./access.js";
import { matchesCronUTC, upcomingCronRunsUTC, utcMinuteKey } from "./cron.js";
import {
  PayloadTooLargeError,
  readBoundedBody,
  sha256Hex,
  verifyBearerToken,
  verifyGitHubSignature,
  verifyHmacSha256,
} from "./crypto.js";
import { renderDashboardHTML } from "./dashboard.js";
import {
  dispatchWorkflow,
  extractJsonString,
  fetchRecentWorkflowRuns,
  fetchRepositoryRunners,
  matchGenericRoutes,
  matchGitHubRoutes,
  matchRuntimeStatus,
  normalizeGitHubWebhook,
  sanitizeEventToken,
  sanitizeExternalId,
} from "./github.js";
import { IngressGuardDO } from "./guard-do.js";
import type {
  Env,
  GitHubWorkflowRunSummary,
  IngressEventKind,
  IngressStats,
  Manifest,
  ManifestAutomation,
  ManifestInventory,
  ManifestTriggerDef,
  ManifestWebhook,
  OverviewResponse,
  TriggerOverviewItem,
} from "./types.js";

export { IngressGuardDO };

const MAX_WEBHOOK_BYTES = 1024 * 1024; // 1 MiB
const ONE_HOUR_MS = 60 * 60 * 1000;
const DEFAULT_MAX_PER_HOUR = 60;
const WEBHOOK_PATH_RE = /^\/webhooks\/([a-zA-Z0-9][a-zA-Z0-9_-]*)$/;
const EMPTY_STATS: IngressStats = {
  totalDispatched: 0,
  totalDuplicates: 0,
  totalRateLimited: 0,
  totalRejected: 0,
  totalIgnored: 0,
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
  source = "",
  deliveryId = "",
): Promise<void> {
  try {
    const statsGuard = env.INGRESS_GUARD.getByName("stats:global");
    if (typeof statsGuard.recordEvent === "function") {
      await statsGuard.recordEvent(nowMs, kind, automationId, repo, detail, source, deliveryId);
    }
  } catch {
    // Non-fatal observability write.
  }
}

function resolveWebhookConfig(manifest: Manifest, source: string): ManifestWebhook | undefined {
  if (Array.isArray(manifest.webhooks)) {
    return manifest.webhooks.find((w) => w.id === source);
  }
  if (source === "github") {
    return {
      id: "github",
      provider: "github",
      auth: {
        type: "hmac-sha256",
        secretBinding: "GITHUB_WEBHOOK_SECRET",
      },
    };
  }
  return undefined;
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
    existing.triggers.push({
      type: "webhook",
      source: r.source,
      ...(r.event ? { event: r.event } : {}),
      ...(r.label ? { label: r.label } : {}),
    });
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

function deriveTriggerDefsFromManifest(manifest: Manifest): ManifestTriggerDef[] {
  if (Array.isArray(manifest.triggers) && manifest.triggers.length > 0) {
    return manifest.triggers;
  }
  const defs: ManifestTriggerDef[] = [];
  for (const w of manifest.webhooks ?? []) {
    defs.push({
      id: w.id,
      type: "webhook",
      enabled: true,
      provider: w.provider,
      authType: w.auth.type,
      secretBinding: w.auth.secretBinding,
      ...(w.rateLimitPerHour ? { rateLimitPerHour: w.rateLimitPerHour } : {}),
    });
  }
  const seenCrons = new Set<string>();
  for (const c of manifest.cronJobs) {
    const id = c.triggerName || `cron:${c.automationId}:${c.cron}`;
    if (seenCrons.has(id)) continue;
    seenCrons.add(id);
    defs.push({
      id,
      type: "cron",
      enabled: true,
      cron: c.cron,
    });
  }
  return defs.sort((a, b) => a.id.localeCompare(b.id));
}

function defaultInventory(manifest: Manifest): ManifestInventory {
  if (manifest.inventory) {
    return manifest.inventory;
  }
  return {
    secretProvidersCount: 0,
    secretProviderTypes: [],
    projectSecretsCount: 0,
    globalSkills: [],
    allowedActorsCount: manifest.allowedActorIds.length,
  };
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
          webhooks: manifest.webhooks?.length ?? 0,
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
            renderDashboardHTML(
              manifest.factoryName,
              env.CONTROL_REPO,
              auth.identity.email,
              manifest.specSha256 ?? "",
            ),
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

        const [runsOutcome, runnerResult] = await Promise.all([
          fetchRecentWorkflowRuns(env, 30, fetchImpl)
            .then((runs) => ({ runs, githubError: undefined as string | undefined }))
            .catch((err) => ({
              runs: [] as GitHubWorkflowRunSummary[],
              githubError: err instanceof Error ? err.message : String(err),
            })),
          fetchRepositoryRunners(env, fetchImpl),
        ]);
        const { runs: recentRuns, githubError } = runsOutcome;

        let ingress: IngressStats = EMPTY_STATS;
        try {
          const statsGuard = env.INGRESS_GUARD.getByName("stats:global");
          if (typeof statsGuard.getStats === "function") {
            ingress = await statsGuard.getStats(50);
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
        const automations = baseAutomations.map((a) => ({
          ...a,
          nextScheduledAt: nextByAuto.get(a.id),
          lastRun: lastRunByAuto.get(a.id),
        }));

        const runtimes = (manifest.runtimes ?? []).map((rt) => matchRuntimeStatus(rt, runnerResult));
        const runtimesOnline = runtimes.filter((r) => r.status === "online").length;
        const runtimesBusy = runtimes.filter((r) => r.status === "busy").length;
        const runtimesOffline = runtimes.filter((r) => r.status === "offline").length;

        let runnerStatusHint: string | undefined;
        if (runnerResult.status === "permission_required") {
          runnerStatusHint =
            "Grant Administration: Read-only on GITHUB_DISPATCH_TOKEN (control repo only) to display live runner online status.";
        } else if (runnerResult.status === "unavailable" && runnerResult.error) {
          runnerStatusHint = runnerResult.error;
        }

        const trigUsageCount = new Map<string, number>();
        for (const a of baseAutomations) {
          const seenForAuto = new Set<string>();
          for (const t of a.triggers) {
            const key = t.name || t.source || (t.type === "cron" && t.cron ? `cron:${a.id}:${t.cron}` : "");
            if (key && !seenForAuto.has(key)) {
              seenForAuto.add(key);
              trigUsageCount.set(key, (trigUsageCount.get(key) ?? 0) + 1);
            }
          }
        }

        const rawTriggers = deriveTriggerDefsFromManifest(manifest);
        const triggers: TriggerOverviewItem[] = rawTriggers.map((t) => {
          const item: TriggerOverviewItem = {
            ...t,
            usedByAutomations: trigUsageCount.get(t.id) ?? 0,
          };
          if (t.type === "webhook") {
            item.routePath = `/webhooks/${t.id}`;
            if (t.secretBinding) {
              const bound = env[t.secretBinding];
              item.secretBound = typeof bound === "string" && bound.trim().length > 0;
            }
          } else if (t.type === "cron" && t.cron) {
            const nextForCron = upcomingCronRunsUTC(
              [{ automationId: t.id, project: "", repo: "", cron: t.cron, runtime: "", concurrency: "queue" }],
              nowDate,
              24,
              1,
            );
            if (nextForCron.length > 0) {
              item.nextScheduledAt = nextForCron[0].scheduledAt;
            }
          }
          return item;
        });

        const projects = manifest.projects ?? [];
        const inventory = defaultInventory(manifest);

        const overview: OverviewResponse = {
          generatedAt: nowDate.toISOString(),
          schemaVersion: manifest.schemaVersion,
          factoryName: manifest.factoryName,
          ...(manifest.specSha256 ? { specSha256: manifest.specSha256 } : {}),
          controlRepo: env.CONTROL_REPO,
          operatorEmail: auth.identity.email,
          counts: {
            automationsTotal: automations.length,
            automationsEnabled: automations.filter((a) => a.enabled).length,
            scheduledNext24h: scheduledNext24h.length,
            activeRuns,
            waitingApprovalRuns,
            recentRuns: recentRuns.length,
            runtimesTotal: runtimes.length,
            runtimesOnline,
            runtimesBusy,
            runtimesOffline,
            triggersTotal: triggers.length,
            triggersEnabled: triggers.filter((t) => t.enabled).length,
            webhooksTotal: triggers.filter((t) => t.type === "webhook").length,
            cronsTotal: triggers.filter((t) => t.type === "cron").length,
            projectsTotal: projects.length,
            secretProvidersTotal: inventory.secretProvidersCount,
            projectSecretsTotal: inventory.projectSecretsCount,
            globalSkillsTotal: inventory.globalSkills.length,
            allowedActorsTotal: inventory.allowedActorsCount,
          },
          runtimes,
          runnerStatusSource: runnerResult.status === "ok" ? "github" : runnerResult.status,
          ...(runnerStatusHint ? { runnerStatusHint } : {}),
          triggers,
          projects,
          inventory,
          automations,
          scheduledNext24h,
          recentRuns,
          ingress,
          ...(githubError ? { githubError } : {}),
        };

        return jsonResponse(overview, 200, { "Cache-Control": "no-store" });
      }

      const webhookMatch = WEBHOOK_PATH_RE.exec(url.pathname);
      if (request.method !== "POST" || !webhookMatch) {
        return jsonResponse({ error: "Not found" }, 404);
      }

      if (!isWebhookHostAllowed(url.hostname.toLowerCase(), env)) {
        return jsonResponse({ error: "Not found" }, 404);
      }

      const source = webhookMatch[1];
      const nowMs = nowFn();
      const wh = resolveWebhookConfig(manifest, source);
      if (!wh) {
        await recordGlobalEvent(env, nowMs, "webhook_rejected", "-", "-", `unknown webhook source "${source}"`, source, "");
        return jsonResponse({ error: "Unknown webhook source" }, 404);
      }

      const secretRaw = env[wh.auth.secretBinding];
      const secret = typeof secretRaw === "string" ? secretRaw : "";
      if (!secret) {
        await recordGlobalEvent(
          env,
          nowMs,
          "webhook_rejected",
          "-",
          "-",
          `missing secret binding ${wh.auth.secretBinding}`,
          source,
          "",
        );
        return jsonResponse({ error: "Webhook secret binding is not configured" }, 503);
      }

      let bodyBytes: Uint8Array;
      try {
        bodyBytes = await readBoundedBody(request, MAX_WEBHOOK_BYTES);
      } catch (err) {
        if (err instanceof PayloadTooLargeError) {
          await recordGlobalEvent(env, nowMs, "webhook_rejected", "-", "-", "payload too large", source, "");
          return jsonResponse({ error: "Payload too large" }, 413);
        }
        return jsonResponse({ error: "Failed to read request body" }, 400);
      }

      const parsedDefaultLimit = Number(env.RATE_LIMIT_MAX_PER_HOUR ?? DEFAULT_MAX_PER_HOUR);
      const envMaxPerHour = Number.isFinite(parsedDefaultLimit) && parsedDefaultLimit > 0 ? parsedDefaultLimit : DEFAULT_MAX_PER_HOUR;

      if (wh.provider === "github") {
        const sigHeader = request.headers.get("X-Hub-Signature-256");
        const sigOK = await verifyGitHubSignature(secret, bodyBytes, sigHeader);
        if (!sigOK) {
          logEvent({ event: "webhook_rejected", source, reason: "invalid_signature" });
          await recordGlobalEvent(env, nowMs, "webhook_rejected", "-", "-", "invalid HMAC signature", source, "");
          return jsonResponse({ error: "Invalid webhook signature" }, 401);
        }

        const deliveryId = request.headers.get("X-GitHub-Delivery");
        if (!deliveryId) {
          await recordGlobalEvent(env, nowMs, "webhook_rejected", "-", "-", "missing X-GitHub-Delivery header", source, "");
          return jsonResponse({ error: "Missing X-GitHub-Delivery header" }, 400);
        }

        let payload: unknown;
        try {
          payload = JSON.parse(new TextDecoder().decode(bodyBytes));
        } catch {
          await recordGlobalEvent(env, nowMs, "webhook_rejected", "-", "-", "invalid JSON payload", source, deliveryId);
          return jsonResponse({ error: "Invalid JSON payload" }, 400);
        }

        const ghEvent = request.headers.get("X-GitHub-Event");
        const normalized = normalizeGitHubWebhook(ghEvent, deliveryId, payload);
        if (!normalized) {
          await recordGlobalEvent(
            env,
            nowMs,
            "webhook_ignored",
            "-",
            "-",
            `irrelevant event (${ghEvent ?? "unknown"})`,
            source,
            deliveryId,
          );
          return jsonResponse({ status: "ignored", reason: "irrelevant_event" }, 200);
        }

        if (normalized.isExternalFork) {
          logEvent({
            event: "webhook_ignored",
            source,
            reason: "external_fork",
            repo: normalized.repo,
            deliveryId,
          });
          await recordGlobalEvent(
            env,
            nowMs,
            "webhook_ignored",
            "-",
            normalized.repo,
            `external fork PR #${normalized.itemNumber} blocked`,
            source,
            deliveryId,
          );
          return jsonResponse({ status: "ignored", reason: "external_fork" }, 200);
        }

        if (!manifest.allowedActorIds.includes(normalized.actorId)) {
          logEvent({
            event: "webhook_ignored",
            source,
            reason: "actor_not_allowed",
            repo: normalized.repo,
            actorId: normalized.actorId,
            deliveryId,
          });
          await recordGlobalEvent(
            env,
            nowMs,
            "webhook_ignored",
            "-",
            normalized.repo,
            `actor ${normalized.actorId} not allowlisted`,
            source,
            deliveryId,
          );
          return jsonResponse({ status: "ignored", reason: "actor_not_allowed" }, 200);
        }

        const routes = matchGitHubRoutes(manifest, source, normalized);
        if (routes.length === 0) {
          await recordGlobalEvent(
            env,
            nowMs,
            "webhook_ignored",
            "-",
            normalized.repo,
            `no matching route for ${normalized.event}`,
            source,
            deliveryId,
          );
          return jsonResponse({ status: "ignored", reason: "no_matching_route" }, 200);
        }

        const maxPerHour = wh.rateLimitPerHour ?? envMaxPerHour;
        const dispatched: string[] = [];
        for (const route of routes) {
          const guard = env.INGRESS_GUARD.getByName(`project:${route.project}`);
          const guardKey = `${source}:${deliveryId}:${route.automationId}`;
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
                source,
                deliveryId,
              );
              logEvent({
                event: "webhook_rate_limited",
                source,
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
              source,
              deliveryId,
            );
            return jsonResponse({ status: "ignored", reason: "duplicate" }, 200);
          }

          await dispatchWorkflow(
            env,
            {
              automationId: route.automationId,
              repo: route.repo,
              triggerType: "webhook",
              webhookSource: source,
              event: normalized.event,
              label: normalized.label ?? "",
              externalId: "",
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
            source,
            deliveryId,
          );
          dispatched.push(route.automationId);
          logEvent({
            event: "workflow_dispatched",
            triggerType: "webhook",
            webhookSource: source,
            automationId: route.automationId,
            repo: route.repo,
            actorId: normalized.actorId,
            itemNumber: normalized.itemNumber,
            deliveryId,
          });
        }

        return jsonResponse({ status: "dispatched", source, dispatched }, 202);
      }

      // Generic webhook provider (HMAC-SHA256 or Bearer token).
      let authOK = false;
      if (wh.auth.type === "hmac-sha256") {
        const sigHeaderName = wh.auth.signatureHeader ?? "";
        const sigValue = sigHeaderName ? request.headers.get(sigHeaderName) : null;
        authOK = await verifyHmacSha256(secret, bodyBytes, sigValue, wh.auth.signaturePrefix ?? "");
      } else if (wh.auth.type === "bearer") {
        const authHeaderName = wh.auth.authHeader || "Authorization";
        authOK = await verifyBearerToken(secret, request.headers.get(authHeaderName));
      }

      if (!authOK) {
        logEvent({ event: "webhook_rejected", source, reason: "invalid_auth" });
        await recordGlobalEvent(env, nowMs, "webhook_rejected", "-", "-", `invalid ${wh.auth.type} auth`, source, "");
        return jsonResponse({ error: "Invalid webhook credentials" }, 401);
      }

      const bodyHash = await sha256Hex(bodyBytes);
      const headerDeliveryId = wh.deliveryIdHeader ? request.headers.get(wh.deliveryIdHeader)?.trim() : "";
      const deliveryId = headerDeliveryId || `sha256:${bodyHash.slice(0, 32)}`;

      let payload: unknown = {};
      if (bodyBytes.byteLength > 0) {
        try {
          payload = JSON.parse(new TextDecoder().decode(bodyBytes));
        } catch {
          await recordGlobalEvent(env, nowMs, "webhook_rejected", "-", "-", "invalid JSON payload", source, deliveryId);
          return jsonResponse({ error: "Invalid JSON payload" }, 400);
        }
      }

      const rawEvent = wh.eventHeader
        ? (request.headers.get(wh.eventHeader) ?? "")
        : extractJsonString(payload, wh.eventField);
      const eventName = rawEvent ? sanitizeEventToken(rawEvent) : "";
      if (rawEvent.trim() !== "" && !eventName) {
        await recordGlobalEvent(env, nowMs, "webhook_rejected", "-", "-", "invalid event token format", source, deliveryId);
        return jsonResponse({ error: "Invalid event token format" }, 400);
      }

      const rawExternalId = extractJsonString(payload, wh.externalIdField);
      const externalId = rawExternalId ? sanitizeExternalId(rawExternalId) : "";
      if (rawExternalId.trim() !== "" && !externalId) {
        await recordGlobalEvent(env, nowMs, "webhook_rejected", "-", "-", "invalid externalId format", source, deliveryId);
        return jsonResponse({ error: "Invalid externalId format" }, 400);
      }

      const routes = matchGenericRoutes(manifest, source, eventName);
      if (routes.length === 0) {
        await recordGlobalEvent(
          env,
          nowMs,
          "webhook_ignored",
          "-",
          "-",
          `no matching route${eventName ? ` for ${eventName}` : ""}`,
          source,
          deliveryId,
        );
        return jsonResponse({ status: "ignored", reason: "no_matching_route" }, 200);
      }

      const defaultActorId = String(manifest.allowedActorIds[0] ?? 0);
      const maxPerHour = wh.rateLimitPerHour ?? envMaxPerHour;
      const dispatched: string[] = [];

      for (const route of routes) {
        const guard = env.INGRESS_GUARD.getByName(`project:${route.project}`);
        const guardKey = `${source}:${deliveryId}:${route.automationId}`;
        const decision = await guard.checkAndRecordWebhook(guardKey, nowMs, maxPerHour, ONE_HOUR_MS);
        if (!decision.allowed) {
          if (decision.reason === "rate_limited") {
            await recordGlobalEvent(
              env,
              nowMs,
              "webhook_rate_limited",
              route.automationId,
              route.repo,
              `${eventName || source} rate-limited`,
              source,
              deliveryId,
            );
            return jsonResponse({ status: "rate_limited", project: route.project }, 429);
          }
          await recordGlobalEvent(
            env,
            nowMs,
            "webhook_duplicate",
            route.automationId,
            route.repo,
            `deduped delivery ${deliveryId}`,
            source,
            deliveryId,
          );
          return jsonResponse({ status: "ignored", reason: "duplicate" }, 200);
        }

        // Dispatch strictly bounded reference pointers (never raw webhook payloads).
        await dispatchWorkflow(
          env,
          {
            automationId: route.automationId,
            repo: route.repo,
            triggerType: "webhook",
            webhookSource: source,
            event: eventName,
            label: "",
            externalId,
            actorId: defaultActorId,
            itemNumber: "0",
            deliveryId,
          },
          fetchImpl,
        );

        const detailParts = [eventName || "webhook"];
        if (externalId) detailParts.push(externalId);
        await recordGlobalEvent(
          env,
          nowMs,
          "webhook_dispatched",
          route.automationId,
          route.repo,
          detailParts.join(" · "),
          source,
          deliveryId,
        );
        dispatched.push(route.automationId);
        logEvent({
          event: "workflow_dispatched",
          triggerType: "webhook",
          webhookSource: source,
          automationId: route.automationId,
          repo: route.repo,
          externalId,
          deliveryId,
        });
      }

      return jsonResponse({ status: "dispatched", source, dispatched }, 202);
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
            webhookSource: "",
            event: "",
            label: "",
            externalId: "",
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
          "cron",
          deliveryId,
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
