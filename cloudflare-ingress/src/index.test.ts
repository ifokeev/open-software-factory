import { describe, expect, it } from "vitest";
import { PayloadTooLargeError, readBoundedBody, signGitHubWebhook, verifyGitHubSignature } from "./crypto.js";
import { matchesCronUTC, utcMinuteKey } from "./cron.js";
import { IngressGuardStore, type SqlExecutor } from "./guard-do.js";
import { createWorker } from "./index.js";
import type { Env, GuardDecision, Manifest } from "./types.js";

/**
 * Lightweight deterministic in-memory SQLite mock implementing the exact queries
 * used by IngressGuardStore so tests verify deduplication, rate-window expiry,
 * and cron tick locking without native SQLite bindings.
 */
class InMemoryGuardSQL implements SqlExecutor {
  deliveries = new Map<string, number>();
  rateHits: number[] = [];
  cronFires = new Map<string, number>();

  exec(query: string, ...bindings: unknown[]) {
    const q = query.trim().replace(/\s+/g, " ");
    if (q.startsWith("CREATE TABLE")) {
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
      };
    },
  } as unknown as Env["INGRESS_GUARD"];
}

const sampleManifest: Manifest = {
  schemaVersion: "osfs/0.1",
  factoryName: "test-factory",
  allowedActorIds: [2017148],
  routes: [
    {
      automationId: "fix-issue",
      project: "my-app",
      repo: "myorg/my-app",
      event: "issue_labeled",
      label: "autopilot",
      runtime: "local",
      concurrency: "queue",
    },
    {
      automationId: "review-follow-up",
      project: "my-app",
      repo: "myorg/my-app",
      event: "pr_review_submitted",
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
      triggerType: "github",
      event: "issue_labeled",
      label: "autopilot",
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
      event: "",
      label: "",
      actorId: "2017148",
      itemNumber: "0",
      deliveryId: "cron:nightly-deps:2026-12-14T03:15Z",
    });
  });
});
