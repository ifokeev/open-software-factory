import { describe, expect, it } from "vitest";
import { verifyCloudflareAccessJWT } from "./access.js";
import {
  PayloadTooLargeError,
  readBoundedBody,
  signGitHubWebhook,
  signHmacSha256,
  verifyGitHubSignature,
} from "./crypto.js";
import { matchesCronUTC, upcomingCronRunsUTC, utcMinuteKey } from "./cron.js";
import { IngressGuardStore, type SqlExecutor } from "./guard-do.js";
import { createWorker } from "./index.js";
import type {
  Env,
  GuardDecision,
  IngressEventKind,
  IngressStats,
  Manifest,
  ManifestRetry,
  OperationalState,
  ReceiptOutcome,
  ReceiptSummaryInput,
  WorkItemGuardDecision,
  WorkItemState,
} from "./types.js";

/**
 * Lightweight deterministic in-memory SQLite mock implementing the exact queries
 * used by IngressGuardStore so tests verify deduplication, rate-window expiry,
 * and cron tick locking without native SQLite bindings.
 */
class InMemoryGuardSQL implements SqlExecutor {
  deliveries = new Map<string, number>();
  rateHits: number[] = [];
  cronFires = new Map<string, number>();
  recentEvents: Array<{
    id: number;
    ts: number;
    kind: string;
    source: string;
    delivery_id: string;
    automation_id: string;
    repo: string;
    detail: string;
  }> = [];
  nextEventID = 1;
  workItems = new Map<
    string,
    {
      item_key: string;
      automation_id: string;
      repo: string;
      attempts: number;
      consecutive_failures: number;
      cooldown_until: number;
      circuit_open: number;
      pr_number: number;
      last_receipt_sha: string;
      last_outcome: string;
      updated_at: number;
    }
  >();
  receiptSummaries: Array<{
    id: number;
    ts: number;
    automation_id: string;
    repo: string;
    item_key: string;
    harness: string;
    outcome: ReceiptOutcome;
    checks_passed: number;
    checks_failed: number;
    review_verdict: string;
    duration_ms: number;
    pr_number: number;
    receipt_sha256: string;
  }> = [];
  nextReceiptID = 1;

  exec(query: string, ...bindings: unknown[]) {
    const q = query.trim().replace(/\s+/g, " ");
    if (q.startsWith("CREATE TABLE") || q.startsWith("ALTER TABLE")) {
      return { toArray: () => [] };
    }
    if (q.startsWith("DELETE FROM deliveries")) {
      const cutoff = Number(bindings[0]);
      for (const [k, ts] of this.deliveries.entries()) {
        if (ts < cutoff) this.deliveries.delete(k);
      }
      return { toArray: () => [] };
    }
    if (q.startsWith("DELETE FROM rate_hits")) {
      const cutoff = Number(bindings[0]);
      this.rateHits = this.rateHits.filter((ts) => ts >= cutoff);
      return { toArray: () => [] };
    }
    if (q.startsWith("SELECT delivery_id FROM deliveries")) {
      const id = String(bindings[0]);
      return { toArray: () => (this.deliveries.has(id) ? [{ delivery_id: id }] : []) };
    }
    if (q.startsWith("SELECT COUNT(*) AS cnt FROM rate_hits")) {
      return { toArray: () => [{ cnt: this.rateHits.length }] };
    }
    if (q.startsWith("INSERT INTO deliveries")) {
      this.deliveries.set(String(bindings[0]), Number(bindings[1]));
      return { toArray: () => [] };
    }
    if (q.startsWith("INSERT INTO rate_hits")) {
      this.rateHits.push(Number(bindings[0]));
      return { toArray: () => [] };
    }
    if (q.startsWith("DELETE FROM cron_fires")) {
      const cutoff = Number(bindings[0]);
      for (const [k, ts] of this.cronFires.entries()) {
        if (ts < cutoff) this.cronFires.delete(k);
      }
      return { toArray: () => [] };
    }
    if (q.startsWith("SELECT minute_key FROM cron_fires")) {
      const key = String(bindings[0]);
      return { toArray: () => (this.cronFires.has(key) ? [{ minute_key: key }] : []) };
    }
    if (q.startsWith("INSERT INTO cron_fires")) {
      this.cronFires.set(String(bindings[0]), Number(bindings[1]));
      return { toArray: () => [] };
    }
    if (q.startsWith("DELETE FROM recent_events WHERE ts <")) {
      const cutoff = Number(bindings[0]);
      this.recentEvents = this.recentEvents.filter((e) => e.ts >= cutoff);
      return { toArray: () => [] };
    }
    if (q.startsWith("INSERT INTO recent_events")) {
      this.recentEvents.push({
        id: this.nextEventID++,
        ts: Number(bindings[0]),
        kind: String(bindings[1]),
        source: String(bindings[2] ?? ""),
        delivery_id: String(bindings[3] ?? ""),
        automation_id: String(bindings[4]),
        repo: String(bindings[5]),
        detail: String(bindings[6]),
      });
      return { toArray: () => [] };
    }
    if (q.startsWith("DELETE FROM recent_events WHERE id NOT IN")) {
      const limit = Number(bindings[0]);
      this.recentEvents = [...this.recentEvents].sort((a, b) => b.id - a.id).slice(0, limit);
      return { toArray: () => [] };
    }
    if (q.startsWith("SELECT kind, COUNT(*) AS cnt FROM recent_events")) {
      const counts = new Map<string, number>();
      for (const ev of this.recentEvents) {
        counts.set(ev.kind, (counts.get(ev.kind) ?? 0) + 1);
      }
      return {
        toArray: () => Array.from(counts.entries()).map(([kind, cnt]) => ({ kind, cnt })),
      };
    }
    if (q.startsWith("SELECT id, ts, kind, source, delivery_id, automation_id, repo, detail FROM recent_events")) {
      const limit = Number(bindings[0]);
      return {
        toArray: () => [...this.recentEvents].sort((a, b) => b.id - a.id).slice(0, limit),
      };
    }
    if (q.startsWith("SELECT attempts, consecutive_failures, cooldown_until, circuit_open FROM work_items")) {
      const row = this.workItems.get(String(bindings[0]));
      return { toArray: () => (row ? [row] : []) };
    }
    if (q.startsWith("SELECT attempts FROM work_items")) {
      const row = this.workItems.get(String(bindings[0]));
      return { toArray: () => (row ? [{ attempts: row.attempts }] : []) };
    }
    if (q.startsWith("SELECT attempts, consecutive_failures, pr_number FROM work_items")) {
      const row = this.workItems.get(String(bindings[0]));
      return { toArray: () => (row ? [row] : []) };
    }
    if (q.startsWith("SELECT item_key FROM work_items WHERE item_key =")) {
      const row = this.workItems.get(String(bindings[0]));
      return { toArray: () => (row ? [{ item_key: row.item_key }] : []) };
    }
    if (q.startsWith("INSERT INTO work_items")) {
      if (bindings.length === 4) {
        this.workItems.set(String(bindings[0]), {
          item_key: String(bindings[0]),
          automation_id: String(bindings[1]),
          repo: String(bindings[2]),
          attempts: 1,
          consecutive_failures: 0,
          cooldown_until: 0,
          circuit_open: 0,
          pr_number: 0,
          last_receipt_sha: "",
          last_outcome: "",
          updated_at: Number(bindings[3]),
        });
      } else {
        this.workItems.set(String(bindings[0]), {
          item_key: String(bindings[0]),
          automation_id: String(bindings[1]),
          repo: String(bindings[2]),
          attempts: Number(bindings[3]),
          consecutive_failures: Number(bindings[4]),
          cooldown_until: Number(bindings[5]),
          circuit_open: Number(bindings[6]),
          pr_number: Number(bindings[7]),
          last_receipt_sha: String(bindings[8]),
          last_outcome: String(bindings[9]),
          updated_at: Number(bindings[10]),
        });
      }
      return { toArray: () => [] };
    }
    if (q.startsWith("UPDATE work_items SET attempts = ?, consecutive_failures = ?")) {
      const row = this.workItems.get(String(bindings[8]));
      if (row) {
        row.attempts = Number(bindings[0]);
        row.consecutive_failures = Number(bindings[1]);
        row.cooldown_until = Number(bindings[2]);
        row.circuit_open = Number(bindings[3]);
        row.pr_number = Number(bindings[4]);
        row.last_receipt_sha = String(bindings[5]);
        row.last_outcome = String(bindings[6]);
        row.updated_at = Number(bindings[7]);
      }
      return { toArray: () => [] };
    }
    if (q.startsWith("UPDATE work_items SET attempts =")) {
      const row = this.workItems.get(String(bindings[2]));
      if (row) {
        row.attempts = Number(bindings[0]);
        row.updated_at = Number(bindings[1]);
      }
      return { toArray: () => [] };
    }
    if (q.startsWith("UPDATE work_items SET consecutive_failures = 0, cooldown_until = 0, circuit_open = 0")) {
      const row = this.workItems.get(String(bindings[1]));
      if (row) {
        row.consecutive_failures = 0;
        row.cooldown_until = 0;
        row.circuit_open = 0;
        row.updated_at = Number(bindings[0]);
      }
      return { toArray: () => [] };
    }
    if (q.startsWith("DELETE FROM work_items WHERE item_key NOT IN")) {
      const limit = Number(bindings[0]);
      const sorted = Array.from(this.workItems.values()).sort((a, b) => b.updated_at - a.updated_at).slice(0, limit);
      this.workItems = new Map(sorted.map((r) => [r.item_key, r]));
      return { toArray: () => [] };
    }
    if (q.startsWith("DELETE FROM receipt_summaries WHERE ts <")) {
      const cutoff = Number(bindings[0]);
      this.receiptSummaries = this.receiptSummaries.filter((r) => r.ts >= cutoff);
      return { toArray: () => [] };
    }
    if (q.startsWith("INSERT INTO receipt_summaries")) {
      this.receiptSummaries.push({
        id: this.nextReceiptID++,
        ts: Number(bindings[0]),
        automation_id: String(bindings[1]),
        repo: String(bindings[2]),
        item_key: String(bindings[3]),
        harness: String(bindings[4]),
        outcome: String(bindings[5]) as ReceiptOutcome,
        checks_passed: Number(bindings[6]),
        checks_failed: Number(bindings[7]),
        review_verdict: String(bindings[8]),
        duration_ms: Number(bindings[9]),
        pr_number: Number(bindings[10]),
        receipt_sha256: String(bindings[11]),
      });
      return { toArray: () => [] };
    }
    if (q.startsWith("DELETE FROM receipt_summaries WHERE id NOT IN")) {
      const limit = Number(bindings[0]);
      this.receiptSummaries = [...this.receiptSummaries].sort((a, b) => b.id - a.id).slice(0, limit);
      return { toArray: () => [] };
    }
    if (q.startsWith("SELECT item_key, automation_id, repo, attempts")) {
      const limit = Number(bindings[0]);
      return {
        toArray: () => Array.from(this.workItems.values()).sort((a, b) => b.updated_at - a.updated_at).slice(0, limit),
      };
    }
    if (q.startsWith("SELECT id, ts, automation_id, repo, item_key")) {
      const limit = Number(bindings[0]);
      return {
        toArray: () => [...this.receiptSummaries].sort((a, b) => b.id - a.id).slice(0, limit),
      };
    }
    throw new Error(`Unexpected SQL query in mock: ${q}`);
  }
}

function makeGuardNamespace() {
  const stores = new Map<string, IngressGuardStore>();
  const getStore = (name: string) => {
    let s = stores.get(name);
    if (!s) {
      const sql = new InMemoryGuardSQL();
      s = new IngressGuardStore(sql);
      s.initSchema();
      stores.set(name, s);
    }
    return s;
  };
  return {
    getByName(name: string) {
      const store = getStore(name);
      return {
        async checkAndRecordWebhook(
          deliveryId: string,
          nowMs: number,
          maxPerWindow: number,
          windowMs: number,
        ): Promise<GuardDecision> {
          return store.checkAndRecordWebhook(deliveryId, nowMs, maxPerWindow, windowMs);
        },
        async checkAndRecordCronTick(minuteKey: string, nowMs: number): Promise<GuardDecision> {
          return store.checkAndRecordCronTick(minuteKey, nowMs);
        },
        async recordEvent(
          nowMs: number,
          kind: IngressEventKind,
          automationId: string,
          repo: string,
          detail: string,
          source = "",
          deliveryId = "",
        ): Promise<void> {
          store.recordEvent(nowMs, kind, automationId, repo, detail, source, deliveryId);
        },
        async getStats(limit = 50): Promise<IngressStats> {
          return store.getStats(limit);
        },
        async checkWorkItemGuard(
          itemKey: string,
          nowMs: number,
          policy?: ManifestRetry,
        ): Promise<WorkItemGuardDecision> {
          return store.checkWorkItemGuard(itemKey, nowMs, policy);
        },
        async recordWorkItemAttempt(
          itemKey: string,
          automationId: string,
          repo: string,
          nowMs: number,
        ): Promise<void> {
          store.recordWorkItemAttempt(itemKey, automationId, repo, nowMs);
        },
        async recordReceiptSummary(
          input: ReceiptSummaryInput,
          nowMs: number,
          policy?: ManifestRetry,
        ): Promise<WorkItemState> {
          return store.recordReceiptSummary(input, nowMs, policy);
        },
        async resetWorkItem(itemKey: string, nowMs: number): Promise<boolean> {
          return store.resetWorkItem(itemKey, nowMs);
        },
        async getOperationalState(limit = 50): Promise<OperationalState> {
          return store.getOperationalState(limit);
        },
      };
    },
  } as unknown as Env["INGRESS_GUARD"];
}

const sampleManifest: Manifest = {
  schemaVersion: "osfs/0.1",
  factoryName: "test-factory",
  allowedActorIds: [2017148],
  webhooks: [
    {
      id: "github",
      provider: "github",
      auth: {
        type: "hmac-sha256",
        secretBinding: "GITHUB_WEBHOOK_SECRET",
      },
    },
    {
      id: "sentry",
      provider: "generic",
      auth: {
        type: "hmac-sha256",
        secretBinding: "WEBHOOK_SECRET_SENTRY",
        signatureHeader: "Sentry-Hook-Signature",
      },
      eventField: "action",
      externalIdField: "data.issue.id",
    },
    {
      id: "deploy",
      provider: "generic",
      auth: {
        type: "bearer",
        secretBinding: "WEBHOOK_TOKEN_DEPLOY",
      },
      deliveryIdHeader: "X-Deploy-Delivery",
      eventField: "event",
      externalIdField: "releaseId",
    },
  ],
  routes: [
    {
      automationId: "fix-issue",
      project: "my-app",
      repo: "myorg/my-app",
      source: "github",
      provider: "github",
      event: "issue_labeled",
      label: "autopilot",
      runtime: "local",
      concurrency: "queue",
    },
    {
      automationId: "review-follow-up",
      project: "my-app",
      repo: "myorg/my-app",
      source: "github",
      provider: "github",
      event: "pr_review_submitted",
      runtime: "local",
      concurrency: "queue",
    },
    {
      automationId: "triage-sentry",
      project: "my-app",
      repo: "myorg/my-app",
      source: "sentry",
      provider: "generic",
      event: "issue.created",
      runtime: "local",
      concurrency: "queue",
    },
    {
      automationId: "rollback-check",
      project: "my-app",
      repo: "myorg/my-app",
      source: "deploy",
      provider: "generic",
      runtime: "local",
      concurrency: "queue",
    },
  ],
  cronJobs: [
    {
      automationId: "nightly-deps",
      project: "my-app",
      repo: "myorg/my-app",
      cron: "15 3 * * 1",
      runtime: "local",
      concurrency: "ignore",
    },
  ],
};

describe("crypto helpers", () => {
  it("verifies valid GitHub HMAC-SHA256 signatures and rejects tampering", async () => {
    const body = new TextEncoder().encode('{"hello":"world"}');
    const sig = await signGitHubWebhook("top-secret", body);
    expect(await verifyGitHubSignature("top-secret", body, sig)).toBe(true);
    expect(await verifyGitHubSignature("wrong-secret", body, sig)).toBe(false);
    expect(await verifyGitHubSignature("top-secret", body, "sha256=deadbeef")).toBe(false);
    expect(await verifyGitHubSignature("top-secret", body, null)).toBe(false);
  });

  it("enforces bounded webhook body size", async () => {
    const big = new Uint8Array(64).fill(65);
    const req = new Request("https://hooks.example.com/webhooks/github", {
      method: "POST",
      body: big,
    });
    await expect(readBoundedBody(req, 32)).rejects.toBeInstanceOf(PayloadTooLargeError);
  });
});

describe("cron matcher", () => {
  it("matches exact 5-field UTC cron expressions including Sunday=7", () => {
    const monday = new Date("2026-12-14T03:15:00Z"); // Monday
    expect(matchesCronUTC("15 3 * * 1", monday)).toBe(true);
    expect(matchesCronUTC("*/5 * * * *", monday)).toBe(true);
    expect(matchesCronUTC("16 3 * * 1", monday)).toBe(false);

    const sunday = new Date("2026-12-13T00:00:00Z");
    expect(matchesCronUTC("0 0 * * 7", sunday)).toBe(true);
    expect(matchesCronUTC("0 0 * * 0", sunday)).toBe(true);
    expect(utcMinuteKey(sunday)).toBe("2026-12-13T00:00Z");
  });
});

describe("IngressGuardStore", () => {
  it("deduplicates deliveries and enforces sliding-window rate limits", () => {
    const store = new IngressGuardStore(new InMemoryGuardSQL());
    store.initSchema();

    expect(store.checkAndRecordWebhook("d1", 1000, 2, 60_000)).toEqual({ allowed: true, count: 1 });
    expect(store.checkAndRecordWebhook("d1", 1001, 2, 60_000)).toEqual({ allowed: false, reason: "duplicate" });
    expect(store.checkAndRecordWebhook("d2", 2000, 2, 60_000)).toEqual({ allowed: true, count: 2 });
    expect(store.checkAndRecordWebhook("d3", 3000, 2, 60_000)).toEqual({
      allowed: false,
      reason: "rate_limited",
      count: 2,
    });
    // Window expires cleanly.
    expect(store.checkAndRecordWebhook("d4", 70_000, 2, 60_000)).toEqual({ allowed: true, count: 1 });
  });
});

describe("Worker fetch & scheduled handlers", () => {
  async function signedWebhookRequest(secret: string, event: string, deliveryId: string, bodyObj: unknown): Promise<Request> {
    const raw = new TextEncoder().encode(JSON.stringify(bodyObj));
    const sig = await signGitHubWebhook(secret, raw);
    return new Request("https://hooks.example.com/webhooks/github", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-GitHub-Event": event,
        "X-GitHub-Delivery": deliveryId,
        "X-Hub-Signature-256": sig,
      },
      body: raw,
    });
  }

  it("handles healthz, rejects bad HMAC, drops untrusted actors/forks, dispatches reference-only payloads, and deduplicates", async () => {
    const dispatches: Array<{ url: string; body: Record<string, unknown> }> = [];
    let currentTime = 1_700_000_000_000;

    const worker = createWorker({
      manifest: sampleManifest,
      now: () => currentTime,
      fetchImpl: async (input, init) => {
        dispatches.push({
          url: String(input),
          body: JSON.parse(String(init?.body ?? "{}")),
        });
        return new Response(null, { status: 204 });
      },
    });

    const env: Env = {
      INGRESS_GUARD: makeGuardNamespace(),
      GITHUB_WEBHOOK_SECRET: "whsec_test",
      GITHUB_DISPATCH_TOKEN: "ghp_dispatch_only",
      CONTROL_REPO: "myorg/my-factory",
      RATE_LIMIT_MAX_PER_HOUR: "2",
    };

    const callFetch = (req: Request) =>
      worker.fetch!(req as unknown as Parameters<NonNullable<typeof worker.fetch>>[0], env, {} as ExecutionContext);

    // 1. Health check.
    const healthResp = await callFetch(new Request("https://hooks.example.com/healthz"));
    expect(healthResp.status).toBe(200);

    // 2. Bad HMAC rejected.
    const badSigReq = new Request("https://hooks.example.com/webhooks/github", {
      method: "POST",
      headers: { "X-Hub-Signature-256": "sha256=0000", "X-GitHub-Delivery": "x1", "X-GitHub-Event": "issues" },
      body: "{}",
    });
    expect((await callFetch(badSigReq)).status).toBe(401);

    // 3. Unallowlisted actor ignored.
    const untrustedReq = await signedWebhookRequest("whsec_test", "issues", "del-untrusted", {
      action: "labeled",
      repository: { full_name: "myorg/my-app" },
      sender: { id: 999999 },
      label: { name: "autopilot" },
      issue: { number: 12, body: "pwn me" },
    });
    const untrustedResp = await callFetch(untrustedReq);
    expect(untrustedResp.status).toBe(200);
    expect(await untrustedResp.json()).toEqual({ status: "ignored", reason: "actor_not_allowed" });

    // 4. External fork PR review ignored.
    const forkReq = await signedWebhookRequest("whsec_test", "pull_request_review", "del-fork", {
      action: "submitted",
      repository: { full_name: "myorg/my-app" },
      sender: { id: 2017148 },
      pull_request: {
        number: 55,
        head: { repo: { full_name: "attacker/my-app", fork: true } },
      },
    });
    const forkResp = await callFetch(forkReq);
    expect(forkResp.status).toBe(200);
    expect(await forkResp.json()).toEqual({ status: "ignored", reason: "external_fork" });

    // 5. Valid issue_labeled triggers reference-only workflow_dispatch.
    const validReq = await signedWebhookRequest("whsec_test", "issues", "del-1", {
      action: "labeled",
      repository: { full_name: "myorg/my-app" },
      sender: { id: 2017148 },
      label: { name: "autopilot" },
      issue: { number: 42, body: "SECRET_PROMPT_INJECTION_DO_NOT_FORWARD" },
    });
    const okResp = await callFetch(validReq);
    expect(okResp.status).toBe(202);
    expect(dispatches).toHaveLength(1);
    expect(dispatches[0].url).toBe(
      "https://api.github.com/repos/myorg/my-factory/actions/workflows/factory-dispatch.yml/dispatches",
    );
    expect(dispatches[0].body.ref).toBe("main");
    expect(JSON.stringify(dispatches[0].body)).not.toContain("SECRET_PROMPT_INJECTION_DO_NOT_FORWARD");
    expect(dispatches[0].body.inputs).toEqual({
      automationId: "fix-issue",
      repo: "myorg/my-app",
      triggerType: "webhook",
      webhookSource: "github",
      event: "issue_labeled",
      label: "autopilot",
      externalId: "",
      actorId: "2017148",
      itemNumber: "42",
      deliveryId: "del-1",
    });

    // 6. Duplicate delivery ignored.
    const dupReq = await signedWebhookRequest("whsec_test", "issues", "del-1", {
      action: "labeled",
      repository: { full_name: "myorg/my-app" },
      sender: { id: 2017148 },
      label: { name: "autopilot" },
      issue: { number: 42 },
    });
    const dupResp = await callFetch(dupReq);
    expect(dupResp.status).toBe(200);
    expect(await dupResp.json()).toEqual({ status: "ignored", reason: "duplicate" });

    // 7. Second distinct delivery allowed, third hits rate limit (429).
    const secondReq = await signedWebhookRequest("whsec_test", "issues", "del-2", {
      action: "labeled",
      repository: { full_name: "myorg/my-app" },
      sender: { id: 2017148 },
      label: { name: "autopilot" },
      issue: { number: 43 },
    });
    expect((await callFetch(secondReq)).status).toBe(202);

    const thirdReq = await signedWebhookRequest("whsec_test", "issues", "del-3", {
      action: "labeled",
      repository: { full_name: "myorg/my-app" },
      sender: { id: 2017148 },
      label: { name: "autopilot" },
      issue: { number: 44 },
    });
    expect((await callFetch(thirdReq)).status).toBe(429);
  });

  it("fires scheduled UTC cron jobs exactly once per matching minute", async () => {
    const dispatches: Array<Record<string, unknown>> = [];
    const worker = createWorker({
      manifest: sampleManifest,
      fetchImpl: async (_input, init) => {
        dispatches.push(JSON.parse(String(init?.body ?? "{}")));
        return new Response(null, { status: 204 });
      },
    });
    const env: Env = {
      INGRESS_GUARD: makeGuardNamespace(),
      GITHUB_WEBHOOK_SECRET: "whsec",
      GITHUB_DISPATCH_TOKEN: "tok",
      CONTROL_REPO: "myorg/my-factory",
    };

    const dueMs = new Date("2026-12-14T03:15:00Z").getTime();
    await worker.scheduled!({ scheduledTime: dueMs, cron: "* * * * *", noRetry() {} }, env, {} as ExecutionContext);
    // Re-running same minute must deduplicate cleanly.
    await worker.scheduled!({ scheduledTime: dueMs, cron: "* * * * *", noRetry() {} }, env, {} as ExecutionContext);
    // Non-matching minute must not fire.
    await worker.scheduled!(
      { scheduledTime: new Date("2026-12-14T03:16:00Z").getTime(), cron: "* * * * *", noRetry() {} },
      env,
      {} as ExecutionContext,
    );

    expect(dispatches).toHaveLength(1);
    expect(dispatches[0].inputs).toEqual({
      automationId: "nightly-deps",
      repo: "myorg/my-app",
      triggerType: "cron",
      webhookSource: "",
      event: "",
      label: "",
      externalId: "",
      actorId: "2017148",
      itemNumber: "0",
      deliveryId: "cron:nightly-deps:2026-12-14T03:15Z",
    });
  });

  it("handles generic HMAC-SHA256 & Bearer Cloudflare webhooks, bounded externalId, and full ingress logs", async () => {
    const dispatches: Array<Record<string, unknown>> = [];
    const guardNS = makeGuardNamespace();
    let now = 1_750_000_000_000;

    const worker = createWorker({
      manifest: sampleManifest,
      now: () => now,
      fetchImpl: async (_input, init) => {
        dispatches.push(JSON.parse(String(init?.body ?? "{}")));
        return new Response(null, { status: 204 });
      },
    });

    const env: Env = {
      INGRESS_GUARD: guardNS,
      GITHUB_WEBHOOK_SECRET: "gh_sec",
      WEBHOOK_SECRET_SENTRY: "sentry_sec",
      WEBHOOK_TOKEN_DEPLOY: "deploy_tok",
      GITHUB_DISPATCH_TOKEN: "ghp_tok",
      CONTROL_REPO: "myorg/my-factory",
    };
    const callFetch = (req: Request) =>
      worker.fetch!(req as unknown as Parameters<NonNullable<typeof worker.fetch>>[0], env, {} as ExecutionContext);

    // 1. Unknown webhook source returns 404 and logs webhook_rejected.
    expect(
      (await callFetch(new Request("https://hooks.example.com/webhooks/unknown", { method: "POST", body: "{}" }))).status,
    ).toBe(404);

    // 2. Generic HMAC webhook rejects bad signature.
    const sentryBody = new TextEncoder().encode(
      JSON.stringify({
        action: "issue.created",
        data: { issue: { id: "SENTRY-99", description: "UNTRUSTED_STACKTRACE_DO_NOT_FORWARD" } },
      }),
    );
    expect(
      (
        await callFetch(
          new Request("https://hooks.example.com/webhooks/sentry", {
            method: "POST",
            headers: { "Content-Type": "application/json", "Sentry-Hook-Signature": "deadbeef" },
            body: sentryBody,
          }),
        )
      ).status,
    ).toBe(401);

    // 3. Valid HMAC webhook extracts event + externalId and omits body prose.
    const sentrySig = await signHmacSha256("sentry_sec", sentryBody);
    const sentryResp = await callFetch(
      new Request("https://hooks.example.com/webhooks/sentry", {
        method: "POST",
        headers: { "Content-Type": "application/json", "Sentry-Hook-Signature": sentrySig },
        body: sentryBody,
      }),
    );
    expect(sentryResp.status).toBe(202);
    expect(dispatches).toHaveLength(1);
    expect(JSON.stringify(dispatches[0])).not.toContain("UNTRUSTED_STACKTRACE_DO_NOT_FORWARD");
    expect(dispatches[0].inputs).toMatchObject({
      automationId: "triage-sentry",
      repo: "myorg/my-app",
      triggerType: "webhook",
      webhookSource: "sentry",
      event: "issue.created",
      externalId: "SENTRY-99",
    });

    // 4. Replaying exact same body without deliveryId header is deduplicated via SHA-256 hash.
    const dupResp = await callFetch(
      new Request("https://hooks.example.com/webhooks/sentry", {
        method: "POST",
        headers: { "Content-Type": "application/json", "Sentry-Hook-Signature": sentrySig },
        body: sentryBody,
      }),
    );
    expect(dupResp.status).toBe(200);
    expect(await dupResp.json()).toEqual({ status: "ignored", reason: "duplicate" });

    // 5. Generic Bearer webhook dispatches cleanly and rejects bad externalId characters.
    const deployResp = await callFetch(
      new Request("https://hooks.example.com/webhooks/deploy", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: "Bearer deploy_tok",
          "X-Deploy-Delivery": "dep-1",
        },
        body: JSON.stringify({ event: "deploy.failed", releaseId: "rel-2026.12" }),
      }),
    );
    expect(deployResp.status).toBe(202);
    expect(dispatches[1].inputs).toMatchObject({
      automationId: "rollback-check",
      webhookSource: "deploy",
      externalId: "rel-2026.12",
      deliveryId: "dep-1",
    });

    const unsafeExtResp = await callFetch(
      new Request("https://hooks.example.com/webhooks/deploy", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: "Bearer deploy_tok",
          "X-Deploy-Delivery": "dep-bad",
        },
        body: JSON.stringify({ event: "deploy.failed", releaseId: "bad id\nwith spaces" }),
      }),
    );
    expect(unsafeExtResp.status).toBe(400);

    // 6. Stats ring buffer captured dispatched, duplicates, and rejected entries with source & deliveryId.
    const stats = await guardNS.getByName("stats:global").getStats(50);
    expect(stats.totalDispatched).toBe(2);
    expect(stats.totalDuplicates).toBe(1);
    expect(stats.totalRejected).toBe(3);
    expect(stats.recentEvents.some((e) => e.source === "sentry" && e.kind === "webhook_dispatched")).toBe(true);
    expect(stats.recentEvents.some((e) => e.source === "deploy" && e.deliveryId === "dep-1")).toBe(true);
  });
});

function toBase64Url(bytes: Uint8Array): string {
  let str = "";
  for (const b of bytes) str += String.fromCharCode(b);
  return btoa(str).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "");
}

async function signTestJWT(
  privateKey: CryptoKey,
  kid: string,
  payloadObj: Record<string, unknown>,
): Promise<string> {
  const enc = new TextEncoder();
  const headerB64 = toBase64Url(enc.encode(JSON.stringify({ alg: "RS256", typ: "JWT", kid })));
  const payloadB64 = toBase64Url(enc.encode(JSON.stringify(payloadObj)));
  const sig = new Uint8Array(
    await crypto.subtle.sign("RSASSA-PKCS1-v1_5", privateKey, enc.encode(`${headerB64}.${payloadB64}`)),
  );
  return `${headerB64}.${payloadB64}.${toBase64Url(sig)}`;
}

describe("Read-only Dashboard & Cloudflare Access Auth", () => {
  it("computes upcoming 24h UTC cron occurrences in chronological order", () => {
    const now = new Date("2026-12-14T02:00:00Z"); // Monday
    const items = upcomingCronRunsUTC(sampleManifest.cronJobs, now, 24, 50);
    expect(items).toHaveLength(1);
    expect(items[0].automationId).toBe("nightly-deps");
    expect(items[0].scheduledAt).toBe("2026-12-14T03:15:00.000Z");
  });

  it("verifies Cloudflare Access RS256 JWTs and fails closed on invalid tokens", async () => {
    const keyPair = (await crypto.subtle.generateKey(
      {
        name: "RSASSA-PKCS1-v1_5",
        modulusLength: 2048,
        publicExponent: new Uint8Array([1, 0, 1]),
        hash: "SHA-256",
      },
      true,
      ["sign", "verify"],
    )) as CryptoKeyPair;

    const pubJwk = (await crypto.subtle.exportKey("jwk", keyPair.publicKey)) as JsonWebKey & { kid?: string };
    pubJwk.kid = "test-kid-1";

    const nowMs = 1_797_100_000_000;
    const nowSec = Math.floor(nowMs / 1000);
    const jwksFetch: typeof fetch = async () =>
      new Response(JSON.stringify({ keys: [pubJwk] }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });

    const baseEnv = {
      ACCESS_TEAM_DOMAIN: "https://test-team.cloudflareaccess.com",
      ACCESS_AUD: "aud-123",
    };

    // Missing Access configuration -> 503 fail closed.
    const misconfigured = await verifyCloudflareAccessJWT(
      new Request("https://hooks.example.com/"),
      { ACCESS_TEAM_DOMAIN: "", ACCESS_AUD: "" },
      { fetchImpl: jwksFetch, now: () => nowMs, disableCache: true },
    );
    expect(misconfigured).toMatchObject({ ok: false, status: 503 });

    // Valid token -> 200 ok + operator email.
    const validToken = await signTestJWT(keyPair.privateKey, "test-kid-1", {
      iss: "https://test-team.cloudflareaccess.com",
      aud: ["aud-123"],
      exp: nowSec + 300,
      email: "operator@example.com",
      sub: "user-1",
    });
    const okRes = await verifyCloudflareAccessJWT(
      new Request("https://hooks.example.com/", { headers: { "Cf-Access-Jwt-Assertion": validToken } }),
      baseEnv,
      { fetchImpl: jwksFetch, now: () => nowMs, disableCache: true },
    );
    expect(okRes).toEqual({ ok: true, identity: { email: "operator@example.com", sub: "user-1" } });

    // Expired token -> 401.
    const expiredToken = await signTestJWT(keyPair.privateKey, "test-kid-1", {
      iss: "https://test-team.cloudflareaccess.com",
      aud: "aud-123",
      exp: nowSec - 10,
      email: "operator@example.com",
    });
    const expRes = await verifyCloudflareAccessJWT(
      new Request("https://hooks.example.com/", { headers: { "Cf-Access-Jwt-Assertion": expiredToken } }),
      baseEnv,
      { fetchImpl: jwksFetch, now: () => nowMs, disableCache: true },
    );
    expect(expRes).toMatchObject({ ok: false, status: 401 });

    // Wrong audience -> 401.
    const wrongAudToken = await signTestJWT(keyPair.privateKey, "test-kid-1", {
      iss: "https://test-team.cloudflareaccess.com",
      aud: "wrong-aud",
      exp: nowSec + 300,
    });
    const audRes = await verifyCloudflareAccessJWT(
      new Request("https://hooks.example.com/", { headers: { "Cf-Access-Jwt-Assertion": wrongAudToken } }),
      baseEnv,
      { fetchImpl: jwksFetch, now: () => nowMs, disableCache: true },
    );
    expect(audRes).toMatchObject({ ok: false, status: 401 });
  });

  it("gates dashboard endpoints by default, enforces Access JWT, and serves overview + UI", async () => {
    const keyPair = (await crypto.subtle.generateKey(
      {
        name: "RSASSA-PKCS1-v1_5",
        modulusLength: 2048,
        publicExponent: new Uint8Array([1, 0, 1]),
        hash: "SHA-256",
      },
      true,
      ["sign", "verify"],
    )) as CryptoKeyPair;
    const pubJwk = (await crypto.subtle.exportKey("jwk", keyPair.publicKey)) as JsonWebKey & { kid?: string };
    pubJwk.kid = "kid-dash";

    const fixedNow = new Date("2026-12-14T02:00:00Z").getTime();
    const guardNS = makeGuardNamespace();
    await guardNS.getByName("stats:global").recordEvent(
      fixedNow - 60_000,
      "webhook_dispatched",
      "fix-issue",
      "myorg/my-app",
      "issue_labeled #42",
      "github",
      "del-42",
    );

    let failGitHub = false;
    const worker = createWorker({
      manifest: {
        ...sampleManifest,
        automations: [
          {
            id: "fix-issue",
            enabled: true,
            project: "my-app",
            repo: "myorg/my-app",
            runtime: "local",
            harness: "codex",
            concurrency: "queue",
            timeout: "30m",
            approvalEnvironment: "prod-gate",
            triggers: [{ type: "webhook", name: "github", source: "github", event: "issue_labeled", label: "autopilot" }],
          },
          {
            id: "nightly-deps",
            enabled: true,
            project: "my-app",
            repo: "myorg/my-app",
            runtime: "local",
            harness: "codex",
            concurrency: "ignore",
            timeout: "30m",
            triggers: [{ type: "cron", name: "nightly-315", cron: "15 3 * * *" }],
          },
        ],
      },
      now: () => fixedNow,
      fetchImpl: async (input) => {
        const u = String(input);
        if (u.endsWith("/cdn-cgi/access/certs")) {
          return new Response(JSON.stringify({ keys: [pubJwk] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          });
        }
        if (failGitHub) {
          return new Response("upstream unavailable", { status: 502 });
        }
        return new Response(
          JSON.stringify({
            workflow_runs: [
              {
                id: 901,
                run_number: 12,
                display_title: "fix-issue · myorg/my-app #42 (webhook)",
                status: "waiting",
                conclusion: null,
                created_at: "2026-12-14T01:55:00Z",
                updated_at: "2026-12-14T01:56:00Z",
                run_started_at: "2026-12-14T01:55:00Z",
                html_url: "https://github.com/myorg/my-factory/actions/runs/901",
              },
            ],
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        );
      },
    });

    const callFetch = (req: Request, envOverride: Partial<Env> = {}) => {
      const env: Env = {
        INGRESS_GUARD: guardNS,
        GITHUB_WEBHOOK_SECRET: "whsec",
        GITHUB_DISPATCH_TOKEN: "gh_tok",
        CONTROL_REPO: "myorg/my-factory",
        DASHBOARD_ENABLED: "true",
        ACCESS_TEAM_DOMAIN: "https://test-team.cloudflareaccess.com",
        ACCESS_AUD: "aud-dash",
        ...envOverride,
      };
      return worker.fetch!(req as unknown as Parameters<NonNullable<typeof worker.fetch>>[0], env, {} as ExecutionContext);
    };

    // Disabled by default -> 404.
    expect((await callFetch(new Request("https://hooks.example.com/"), { DASHBOARD_ENABLED: "false" })).status).toBe(404);

    // Missing JWT -> 401.
    expect((await callFetch(new Request("https://hooks.example.com/api/overview"))).status).toBe(401);

    // Valid Access JWT -> serves HTML UI + full overview JSON.
    const token = await signTestJWT(keyPair.privateKey, "kid-dash", {
      iss: "https://test-team.cloudflareaccess.com",
      aud: "aud-dash",
      exp: Math.floor(fixedNow / 1000) + 600,
      email: "ifokeev@example.com",
      sub: "op-1",
    });

    const htmlResp = await callFetch(
      new Request("https://hooks.example.com/", { headers: { "Cf-Access-Jwt-Assertion": token } }),
    );
    expect(htmlResp.status).toBe(200);
    expect(htmlResp.headers.get("Cache-Control")).toBe("no-store");
    expect(htmlResp.headers.get("X-Frame-Options")).toBe("DENY");
    const html = await htmlResp.text();
    expect(html).toContain("test-factory");
    expect(html).toContain("ifokeev@example.com");
    expect(html).toContain("Webhook & Cron Logs");
    expect(html).toContain('data-log-filter="rejected"');

    const apiResp = await callFetch(
      new Request("https://hooks.example.com/api/overview", { headers: { "Cf-Access-Jwt-Assertion": token } }),
    );
    expect(apiResp.status).toBe(200);
    const data = (await apiResp.json()) as {
      counts: { automationsTotal: number; scheduledNext24h: number; waitingApprovalRuns: number };
      automations: Array<{ id: string; lastRun?: { runNumber: number } }>;
      ingress: IngressStats;
      githubError?: string;
    };
    expect(data.counts.automationsTotal).toBe(2);
    expect(data.counts.scheduledNext24h).toBe(1);
    expect(data.counts.waitingApprovalRuns).toBe(1);
    expect(data.automations.find((a) => a.id === "fix-issue")?.lastRun?.runNumber).toBe(12);
    expect(data.ingress.totalDispatched).toBe(1);
    expect(data.githubError).toBeUndefined();

    // Graceful degradation when GitHub Actions API fails.
    failGitHub = true;
    const degradedResp = await callFetch(
      new Request("https://hooks.example.com/api/overview", { headers: { "Cf-Access-Jwt-Assertion": token } }),
    );
    expect(degradedResp.status).toBe(200);
    const degradedData = (await degradedResp.json()) as { githubError?: string };
    expect(degradedData.githubError).toContain("502");
  });

  it("enforces hostname isolation between WEBHOOK_HOST and DASHBOARD_HOST", async () => {
    const keyPair = (await crypto.subtle.generateKey(
      {
        name: "RSASSA-PKCS1-v1_5",
        modulusLength: 2048,
        publicExponent: new Uint8Array([1, 0, 1]),
        hash: "SHA-256",
      },
      true,
      ["sign", "verify"],
    )) as CryptoKeyPair;
    const pubJwk = (await crypto.subtle.exportKey("jwk", keyPair.publicKey)) as JsonWebKey & { kid?: string };
    pubJwk.kid = "kid-split";

    const fixedNow = new Date("2026-12-14T02:00:00Z").getTime();
    const worker = createWorker({
      manifest: sampleManifest,
      now: () => fixedNow,
      fetchImpl: async (input) => {
        const u = String(input);
        if (u.endsWith("/cdn-cgi/access/certs")) {
          return new Response(JSON.stringify({ keys: [pubJwk] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          });
        }
        return new Response(JSON.stringify({ workflow_runs: [] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      },
    });

    const splitEnv: Env = {
      INGRESS_GUARD: makeGuardNamespace(),
      GITHUB_WEBHOOK_SECRET: "whsec_split",
      GITHUB_DISPATCH_TOKEN: "tok_split",
      CONTROL_REPO: "myorg/my-factory",
      WEBHOOK_HOST: "hooks.example.com",
      DASHBOARD_HOST: "ops.example.com",
      DASHBOARD_ENABLED: "true",
      ACCESS_TEAM_DOMAIN: "https://test-team.cloudflareaccess.com",
      ACCESS_AUD: "aud-split",
    };

    const callFetch = (req: Request) =>
      worker.fetch!(req as unknown as Parameters<NonNullable<typeof worker.fetch>>[0], splitEnv, {} as ExecutionContext);

    const token = await signTestJWT(keyPair.privateKey, "kid-split", {
      iss: "https://test-team.cloudflareaccess.com",
      aud: "aud-split",
      exp: Math.floor(fixedNow / 1000) + 600,
      email: "operator@example.com",
      sub: "op-split",
    });

    const webhookBody = new TextEncoder().encode(
      JSON.stringify({
        action: "labeled",
        repository: { full_name: "myorg/my-app" },
        sender: { id: 2017148 },
        label: { name: "autopilot" },
        issue: { number: 7 },
      }),
    );
    const webhookSig = await signGitHubWebhook("whsec_split", webhookBody);
    const webhookHeaders = {
      "Content-Type": "application/json",
      "X-GitHub-Event": "issues",
      "X-GitHub-Delivery": "del-split-1",
      "X-Hub-Signature-256": webhookSig,
    };

    // 1. ops.example.com serves dashboard + overview, rejects webhooks.
    expect(
      (await callFetch(new Request("https://ops.example.com/", { headers: { "Cf-Access-Jwt-Assertion": token } }))).status,
    ).toBe(200);
    expect(
      (await callFetch(new Request("https://ops.example.com/api/overview", { headers: { "Cf-Access-Jwt-Assertion": token } }))).status,
    ).toBe(200);
    expect(
      (await callFetch(new Request("https://ops.example.com/webhooks/github", { method: "POST", headers: webhookHeaders, body: webhookBody }))).status,
    ).toBe(404);

    // 2. hooks.example.com serves webhooks, rejects dashboard + overview.
    expect(
      (await callFetch(new Request("https://hooks.example.com/", { headers: { "Cf-Access-Jwt-Assertion": token } }))).status,
    ).toBe(404);
    expect(
      (await callFetch(new Request("https://hooks.example.com/api/overview", { headers: { "Cf-Access-Jwt-Assertion": token } }))).status,
    ).toBe(404);
    expect(
      (await callFetch(new Request("https://hooks.example.com/webhooks/github", { method: "POST", headers: webhookHeaders, body: webhookBody }))).status,
    ).toBe(202);

    // 3. Other hostnames (e.g. raw *.workers.dev) are rejected on both endpoints, while /healthz works anywhere.
    expect(
      (await callFetch(new Request("https://rogue.workers.dev/", { headers: { "Cf-Access-Jwt-Assertion": token } }))).status,
    ).toBe(404);
    expect(
      (await callFetch(new Request("https://rogue.workers.dev/webhooks/github", { method: "POST", headers: webhookHeaders, body: webhookBody }))).status,
    ).toBe(404);
    expect((await callFetch(new Request("https://hooks.example.com/healthz"))).status).toBe(200);
  });

  it("reports zero-knowledge manifest inventory, trigger secret readiness, and live runner status", async () => {
    const keyPair = (await crypto.subtle.generateKey(
      {
        name: "RSASSA-PKCS1-v1_5",
        modulusLength: 2048,
        publicExponent: new Uint8Array([1, 0, 1]),
        hash: "SHA-256",
      },
      true,
      ["sign", "verify"],
    )) as CryptoKeyPair;
    const pubJwk = (await crypto.subtle.exportKey("jwk", keyPair.publicKey)) as JsonWebKey & { kid?: string };
    pubJwk.kid = "kid-inv";

    const fixedNow = new Date("2026-12-14T02:00:00Z").getTime();
    let runnersStatus = 200;

    const fullManifest: Manifest = {
      ...sampleManifest,
      specSha256: "a1b2c3d4e5f60718293a4b5c6d7e8f90123456789abcdef0123456789abcdef0",
      triggers: [
        {
          id: "github",
          type: "webhook",
          enabled: true,
          provider: "github",
          authType: "hmac-sha256",
          secretBinding: "GITHUB_WEBHOOK_SECRET",
        },
        {
          id: "sentry",
          type: "webhook",
          enabled: true,
          provider: "generic",
          authType: "hmac-sha256",
          secretBinding: "WEBHOOK_SECRET_SENTRY",
          rateLimitPerHour: 30,
        },
        {
          id: "weekday-morning",
          type: "cron",
          enabled: true,
          cron: "0 6 * * 1-5",
        },
      ],
      runtimes: [
        {
          name: "local",
          location: "local",
          os: "linux",
          arch: "arm64",
          slots: 2,
          isolation: "vm",
          runnerLabels: ["self-hosted", "osf-local"],
          harnesses: [{ name: "codex", authMode: "subscription" }],
          projects: ["my-app"],
        },
        {
          name: "hetzner-eu",
          location: "remote",
          os: "linux",
          arch: "x86_64",
          slots: 1,
          isolation: "vm",
          runnerLabels: ["self-hosted", "hetzner-eu"],
          harnesses: [{ name: "claude-code", authMode: "subscription" }],
          projects: ["my-app"],
        },
        {
          name: "backup-vm",
          location: "remote",
          os: "linux",
          arch: "x86_64",
          slots: 1,
          isolation: "vm",
          runnerLabels: ["self-hosted", "backup-vm"],
          harnesses: [{ name: "codex", authMode: "subscription" }],
          projects: ["my-app"],
        },
      ],
      projects: [{ id: "my-app", repo: "myorg/my-app", defaultRuntime: "local", secretCount: 3 }],
      inventory: {
        secretProvidersCount: 2,
        secretProviderTypes: ["1password", "sops"],
        projectSecretsCount: 3,
        globalSkills: ["conventional-commits", "pr-hygiene"],
        allowedActorsCount: 1,
      },
    };

    const worker = createWorker({
      manifest: fullManifest,
      now: () => fixedNow,
      fetchImpl: async (input) => {
        const u = String(input);
        if (u.endsWith("/cdn-cgi/access/certs")) {
          return new Response(JSON.stringify({ keys: [pubJwk] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          });
        }
        if (u.includes("/actions/runners")) {
          if (runnersStatus === 403) {
            return new Response(JSON.stringify({ message: "Resource not accessible by personal access token" }), {
              status: 403,
              headers: { "Content-Type": "application/json" },
            });
          }
          return new Response(
            JSON.stringify({
              runners: [
                {
                  id: 1,
                  name: "osf-local-1",
                  os: "linux",
                  status: "online",
                  busy: false,
                  labels: [{ name: "self-hosted" }, { name: "osf-local" }, { name: "arm64" }],
                },
                {
                  id: 2,
                  name: "osf-hetzner-1",
                  os: "linux",
                  status: "online",
                  busy: true,
                  labels: [{ name: "self-hosted" }, { name: "hetzner-eu" }],
                },
                {
                  id: 3,
                  name: "osf-backup-1",
                  os: "linux",
                  status: "offline",
                  busy: false,
                  labels: [{ name: "self-hosted" }, { name: "backup-vm" }],
                },
              ],
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          );
        }
        return new Response(JSON.stringify({ workflow_runs: [] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      },
    });

    const token = await signTestJWT(keyPair.privateKey, "kid-inv", {
      iss: "https://test-team.cloudflareaccess.com",
      aud: "aud-inv",
      exp: Math.floor(fixedNow / 1000) + 600,
      email: "operator@example.com",
      sub: "op-inv",
    });

    // Notice WEBHOOK_SECRET_SENTRY intentionally omitted to test secretBound=false without leaking GITHUB_WEBHOOK_SECRET value.
    const env: Env = {
      INGRESS_GUARD: makeGuardNamespace(),
      GITHUB_WEBHOOK_SECRET: "SUPER_SECRET_DO_NOT_LEAK_WH",
      GITHUB_DISPATCH_TOKEN: "SUPER_SECRET_DISPATCH_TOKEN",
      CONTROL_REPO: "myorg/my-factory",
      DASHBOARD_ENABLED: "true",
      ACCESS_TEAM_DOMAIN: "https://test-team.cloudflareaccess.com",
      ACCESS_AUD: "aud-inv",
    };

    const callFetch = (req: Request) =>
      worker.fetch!(req as unknown as Parameters<NonNullable<typeof worker.fetch>>[0], env, {} as ExecutionContext);

    const htmlResp = await callFetch(
      new Request("https://hooks.example.com/", { headers: { "Cf-Access-Jwt-Assertion": token } }),
    );
    expect(htmlResp.status).toBe(200);
    const html = await htmlResp.text();
    expect(html).toContain("Runtimes Online");
    expect(html).toContain("Manifest Inventory");
    expect(html).toContain("spec #a1b2c3d4");

    const apiResp = await callFetch(
      new Request("https://hooks.example.com/api/overview", { headers: { "Cf-Access-Jwt-Assertion": token } }),
    );
    expect(apiResp.status).toBe(200);
    const overviewText = await apiResp.text();
    expect(overviewText).not.toContain("SUPER_SECRET_DO_NOT_LEAK_WH");
    expect(overviewText).not.toContain("SUPER_SECRET_DISPATCH_TOKEN");

    const data = JSON.parse(overviewText) as {
      specSha256: string;
      runnerStatusSource: string;
      runnerStatusHint?: string;
      githubError?: string;
      counts: Record<string, number>;
      runtimes: Array<{ name: string; status: string; runnersOnline: number; runnersBusy: number }>;
      triggers: Array<{ id: string; secretBound?: boolean; routePath?: string }>;
      projects: Array<{ id: string; secretCount: number }>;
      inventory: { secretProvidersCount: number; secretProviderTypes: string[]; globalSkills: string[] };
    };

    expect(data.specSha256).toBe(fullManifest.specSha256);
    expect(data.runnerStatusSource).toBe("github");
    expect(data.githubError).toBeUndefined();
    expect(data.counts.runtimesTotal).toBe(3);
    expect(data.counts.runtimesOnline).toBe(1);
    expect(data.counts.runtimesBusy).toBe(1);
    expect(data.counts.runtimesOffline).toBe(1);
    expect(data.runtimes.find((r) => r.name === "local")?.status).toBe("online");
    expect(data.runtimes.find((r) => r.name === "hetzner-eu")?.status).toBe("busy");
    expect(data.runtimes.find((r) => r.name === "backup-vm")?.status).toBe("offline");
    expect(data.triggers.find((t) => t.id === "github")?.secretBound).toBe(true);
    expect(data.triggers.find((t) => t.id === "sentry")?.secretBound).toBe(false);
    expect(data.triggers.find((t) => t.id === "sentry")?.routePath).toBe("/webhooks/sentry");
    expect(data.inventory.secretProviderTypes).toEqual(["1password", "sops"]);
    expect(data.projects[0].secretCount).toBe(3);

    // 403 on /actions/runners must degrade gracefully without setting githubError.
    runnersStatus = 403;
    const permResp = await callFetch(
      new Request("https://hooks.example.com/api/overview", { headers: { "Cf-Access-Jwt-Assertion": token } }),
    );
    expect(permResp.status).toBe(200);
    const permData = (await permResp.json()) as typeof data;
    expect(permData.runnerStatusSource).toBe("permission_required");
    expect(permData.runnerStatusHint).toContain("Administration: Read-only");
    expect(permData.githubError).toBeUndefined();
    expect(permData.runtimes.every((r) => r.status === "unknown")).toBe(true);
  });

  it("enforces work-item cooldowns and circuit breakers, records signed receipt callbacks, and supports operator reset", async () => {
    const keyPair = (await crypto.subtle.generateKey(
      {
        name: "RSASSA-PKCS1-v1_5",
        modulusLength: 2048,
        publicExponent: new Uint8Array([1, 0, 1]),
        hash: "SHA-256",
      },
      true,
      ["sign", "verify"],
    )) as CryptoKeyPair;
    const pubJwk = (await crypto.subtle.exportKey("jwk", keyPair.publicKey)) as JsonWebKey & { kid?: string };
    pubJwk.kid = "kid-guard";
    let currentNow = Date.UTC(2026, 11, 16, 18, 0, 0);
    let dispatchedCount = 0;

    const retryManifest: Manifest = {
      schemaVersion: "osfs/0.1",
      factoryName: "guard-factory",
      allowedActorIds: [2017148],
      webhooks: [
        {
          id: "github",
          provider: "github",
          auth: { type: "hmac-sha256", secretBinding: "GITHUB_WEBHOOK_SECRET" },
        },
      ],
      routes: [
        {
          automationId: "fix-issue",
          project: "my-app",
          repo: "myorg/my-app",
          source: "github",
          provider: "github",
          event: "issue_labeled",
          label: "autopilot",
          runtime: "local",
          concurrency: "queue",
          retry: { maxAttempts: 5, cooldownMs: 60_000, circuitBreakerThreshold: 2 },
        },
      ],
      cronJobs: [],
      automations: [
        {
          id: "fix-issue",
          enabled: true,
          project: "my-app",
          repo: "myorg/my-app",
          runtime: "local",
          harness: "codex",
          concurrency: "queue",
          timeout: "30m",
          retry: { maxAttempts: 5, cooldownMs: 60_000, circuitBreakerThreshold: 2 },
          triggers: [{ type: "webhook", source: "github", event: "issue_labeled", label: "autopilot" }],
        },
      ],
    };

    const worker = createWorker({
      manifest: retryManifest,
      now: () => currentNow,
      fetchImpl: async (input) => {
        const u = String(input);
        if (u.endsWith("/cdn-cgi/access/certs")) {
          return new Response(JSON.stringify({ keys: [pubJwk] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          });
        }
        if (u.includes("/dispatches")) {
          dispatchedCount++;
          return new Response(null, { status: 204 });
        }
        return new Response(JSON.stringify({ workflow_runs: [], runners: [] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      },
    });

    const env: Env = {
      INGRESS_GUARD: makeGuardNamespace(),
      GITHUB_WEBHOOK_SECRET: "gh_wh_secret",
      GITHUB_DISPATCH_TOKEN: "gh_disp_token",
      RECEIPT_CALLBACK_SECRET: "cb_secret_123",
      CONTROL_REPO: "myorg/my-factory",
      WEBHOOK_HOST: "hooks.example.com",
      DASHBOARD_HOST: "dash.example.com",
      DASHBOARD_ENABLED: "true",
      ACCESS_TEAM_DOMAIN: "https://test-team.cloudflareaccess.com",
      ACCESS_AUD: "aud-guard",
    };

    const sendLabelWebhook = async (deliveryId: string) => {
      const payload = new TextEncoder().encode(
        JSON.stringify({
          action: "labeled",
          label: { name: "autopilot" },
          sender: { id: 2017148 },
          repository: { full_name: "myorg/my-app" },
          issue: { number: 77 },
        }),
      );
      const sig = await signGitHubWebhook(env.GITHUB_WEBHOOK_SECRET, payload);
      return worker.fetch!(
        new Request("https://hooks.example.com/webhooks/github", {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-GitHub-Event": "issues",
            "X-GitHub-Delivery": deliveryId,
            "X-Hub-Signature-256": sig,
          },
          body: payload,
        }) as unknown as Parameters<NonNullable<typeof worker.fetch>>[0],
        env,
        {} as ExecutionContext,
      );
    };

    const sendReceipt = async (outcome: ReceiptOutcome, sigSecret = "cb_secret_123") => {
      const body = new TextEncoder().encode(
        JSON.stringify({
          automationId: "fix-issue",
          repo: "myorg/my-app",
          itemKey: "fix-issue:myorg/my-app#77",
          harness: "codex",
          outcome,
          checksPassed: outcome === "success" ? 2 : 1,
          checksFailed: outcome === "success" ? 0 : 1,
          durationMs: 1500,
          prNumber: 12,
          receiptSha256: "a".repeat(64),
        }),
      );
      const sig = await signHmacSha256(sigSecret, body, "sha256=");
      return worker.fetch!(
        new Request("https://hooks.example.com/callbacks/receipt", {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-OSF-Signature-256": sig,
          },
          body,
        }) as unknown as Parameters<NonNullable<typeof worker.fetch>>[0],
        env,
        {} as ExecutionContext,
      );
    };

    // 1. First webhook dispatches normally.
    expect((await sendLabelWebhook("del-1")).status).toBe(202);
    expect(dispatchedCount).toBe(1);

    // 2. Callback with invalid HMAC is rejected (401); split-host blocks callback on dash host (404).
    expect((await sendReceipt("check_failed", "wrong_secret")).status).toBe(401);
    const badHostResp = await worker.fetch!(
      new Request("https://dash.example.com/callbacks/receipt", { method: "POST", body: "{}" }) as unknown as Parameters<NonNullable<typeof worker.fetch>>[0],
      env,
      {} as ExecutionContext,
    );
    expect(badHostResp.status).toBe(404);

    // 3. Valid failure callback #1 sets 60s cooldown. Immediate retry returns 429 cooldown.
    const cb1 = await sendReceipt("check_failed");
    expect(cb1.status).toBe(200);
    const cooldownResp = await sendLabelWebhook("del-2");
    expect(cooldownResp.status).toBe(429);
    expect(dispatchedCount).toBe(1);

    // 4. Advance past 60s cooldown -> second attempt allowed, then failure #2 opens circuit breaker.
    currentNow += 61_000;
    expect((await sendLabelWebhook("del-3")).status).toBe(202);
    expect(dispatchedCount).toBe(2);
    const cb2 = await sendReceipt("failure");
    expect(cb2.status).toBe(200);

    // Open circuit blocks even after cooldown expires.
    currentNow += 5 * 60_000;
    const blockedResp = await sendLabelWebhook("del-4");
    expect(blockedResp.status).toBe(200);
    const blockedBody = (await blockedResp.json()) as { status: string; reason: string };
    expect(blockedBody.status).toBe("blocked");
    expect(blockedBody.reason).toBe("circuit_open");
    expect(dispatchedCount).toBe(2);

    // 5. Operator overview shows 1 open circuit; reset endpoint clears circuit via Access JWT.
    const token = await signTestJWT(keyPair.privateKey, "kid-guard", {
      iss: "https://test-team.cloudflareaccess.com",
      aud: "aud-guard",
      exp: Math.floor(currentNow / 1000) + 600,
      email: "operator@example.com",
      sub: "op-guard",
    });
    const ovResp = await worker.fetch!(
      new Request("https://dash.example.com/api/overview", {
        headers: { "Cf-Access-Jwt-Assertion": token },
      }) as unknown as Parameters<NonNullable<typeof worker.fetch>>[0],
      env,
      {} as ExecutionContext,
    );
    const ovData = (await ovResp.json()) as { counts: { openCircuits: number }; operational: OperationalState };
    expect(ovData.counts.openCircuits).toBe(1);
    expect(ovData.operational.recentReceipts.length).toBe(2);

    const resetResp = await worker.fetch!(
      new Request("https://dash.example.com/api/work-items/reset", {
        method: "POST",
        headers: { "Cf-Access-Jwt-Assertion": token, "Content-Type": "application/json" },
        body: JSON.stringify({ itemKey: "fix-issue:myorg/my-app#77" }),
      }) as unknown as Parameters<NonNullable<typeof worker.fetch>>[0],
      env,
      {} as ExecutionContext,
    );
    expect(resetResp.status).toBe(200);

    // 6. Webhook dispatches again after reset, and success callback clears failure streak.
    expect((await sendLabelWebhook("del-5")).status).toBe(202);
    expect(dispatchedCount).toBe(3);
    expect((await sendReceipt("success")).status).toBe(200);
  });

  it("supports DRY_RUN_DISPATCH only in dev mode, keeps HMAC enforced, ignores it in prod, and exposes zero-knowledge artifact store counts", async () => {
    let dispatchedCount = 0;
    const artManifest: Manifest = {
      ...sampleManifest,
      inventory: {
        secretProvidersCount: 1,
        secretProviderTypes: ["env"],
        projectSecretsCount: 2,
        artifactStoresCount: 2,
        artifactStoreTypes: ["r2", "cloudflare-artifacts"],
        globalSkills: ["pr-hygiene"],
        allowedActorsCount: 1,
      },
    };
    const worker = createWorker({
      manifest: artManifest,
      fetchImpl: async (input) => {
        if (String(input).includes("/dispatches")) {
          dispatchedCount++;
          return new Response(null, { status: 204 });
        }
        return new Response(JSON.stringify({ workflow_runs: [], runners: [] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      },
    });

    const devEnv: Env = {
      INGRESS_GUARD: makeGuardNamespace(),
      GITHUB_WEBHOOK_SECRET: "gh_sec",
      WEBHOOK_SECRET_SENTRY: "sentry_sec",
      GITHUB_DISPATCH_TOKEN: "gh_disp",
      CONTROL_REPO: "myorg/my-factory",
      DASHBOARD_ENABLED: "true",
      DASHBOARD_DEV_BYPASS_ACCESS: "true",
      DRY_RUN_DISPATCH: "true",
    };

    const callFetch = (req: Request, env: Env) =>
      worker.fetch!(req as unknown as Parameters<NonNullable<typeof worker.fetch>>[0], env, {} as ExecutionContext);

    // Bad HMAC still fails closed in dev dry-run mode.
    const badReq = new Request("https://hooks.example.com/webhooks/github", {
      method: "POST",
      headers: { "X-Hub-Signature-256": "sha256=deadbeef", "X-GitHub-Delivery": "d-bad", "X-GitHub-Event": "issues" },
      body: "{}",
    });
    expect((await callFetch(badReq, devEnv)).status).toBe(401);

    // Valid GitHub webhook returns 202 with dryRun: true and zero outbound dispatch calls.
    const ghBody = new TextEncoder().encode(
      JSON.stringify({
        action: "labeled",
        repository: { full_name: "myorg/my-app" },
        sender: { id: 2017148 },
        label: { name: "autopilot" },
        issue: { number: 88 },
      }),
    );
    const ghSig = await signGitHubWebhook("gh_sec", ghBody);
    const ghResp = await callFetch(
      new Request("https://hooks.example.com/webhooks/github", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-GitHub-Event": "issues",
          "X-GitHub-Delivery": "d-gh-dry",
          "X-Hub-Signature-256": ghSig,
        },
        body: ghBody,
      }),
      devEnv,
    );
    expect(ghResp.status).toBe(202);
    expect(await ghResp.json()).toEqual({ status: "dispatched", source: "github", dispatched: ["fix-issue"], dryRun: true });
    expect(dispatchedCount).toBe(0);

    // Valid generic webhook also short-circuits outbound dispatch in dev dry-run mode.
    const sentryBody = new TextEncoder().encode(
      JSON.stringify({ action: "issue.created", data: { issue: { id: "DRY-1" } } }),
    );
    const sentrySig = await signHmacSha256("sentry_sec", sentryBody);
    const sentryResp = await callFetch(
      new Request("https://hooks.example.com/webhooks/sentry", {
        method: "POST",
        headers: { "Content-Type": "application/json", "Sentry-Hook-Signature": sentrySig },
        body: sentryBody,
      }),
      devEnv,
    );
    expect(sentryResp.status).toBe(202);
    expect(await sentryResp.json()).toEqual({ status: "dispatched", source: "sentry", dispatched: ["triage-sentry"], dryRun: true });
    expect(dispatchedCount).toBe(0);

    // Scheduled cron skips outbound dispatch in dev dry-run mode.
    await worker.scheduled!(
      { scheduledTime: new Date("2026-12-14T03:15:00Z").getTime(), cron: "* * * * *", noRetry() {} },
      devEnv,
      {} as ExecutionContext,
    );
    expect(dispatchedCount).toBe(0);

    // Zero-knowledge artifact store counts surface in /api/overview (dev bypass active on loopback).
    const ovResp = await callFetch(new Request("http://127.0.0.1:8787/api/overview"), devEnv);
    expect(ovResp.status).toBe(200);
    const ovData = (await ovResp.json()) as {
      inventory: { artifactStoresCount?: number; artifactStoreTypes?: string[] };
    };
    expect(ovData.inventory.artifactStoresCount).toBe(2);
    expect(ovData.inventory.artifactStoreTypes).toEqual(["r2", "cloudflare-artifacts"]);

    // Production mode (DASHBOARD_DEV_BYPASS_ACCESS absent): DRY_RUN_DISPATCH MUST be ignored.
    const prodEnv: Env = {
      INGRESS_GUARD: makeGuardNamespace(),
      GITHUB_WEBHOOK_SECRET: "gh_sec",
      GITHUB_DISPATCH_TOKEN: "gh_disp",
      CONTROL_REPO: "myorg/my-factory",
      DRY_RUN_DISPATCH: "true",
    };
    const prodResp = await callFetch(
      new Request("https://hooks.example.com/webhooks/github", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-GitHub-Event": "issues",
          "X-GitHub-Delivery": "d-gh-prod",
          "X-Hub-Signature-256": ghSig,
        },
        body: ghBody,
      }),
      prodEnv,
    );
    expect(prodResp.status).toBe(202);
    expect(await prodResp.json()).toEqual({ status: "dispatched", source: "github", dispatched: ["fix-issue"] });
    expect(dispatchedCount).toBe(1);
  });
});
