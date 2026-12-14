import { DurableObject } from "cloudflare:workers";
import type { Env, GuardDecision, IngressEvent, IngressEventKind, IngressStats } from "./types.js";

const SEVEN_DAYS_MS = 7 * 24 * 60 * 60 * 1000;
const MAX_RECENT_EVENTS = 200;

export interface SqlCursor {
  toArray(): Record<string, unknown>[];
}

export interface SqlExecutor {
  exec(query: string, ...bindings: unknown[]): SqlCursor;
}

/**
 * Pure SQLite guard store backing IngressGuardDO (separated so Vitest can test exact SQL behavior directly).
 */
export class IngressGuardStore {
  constructor(private readonly sql: SqlExecutor) {}

  initSchema(): void {
    this.sql.exec(`
      CREATE TABLE IF NOT EXISTS deliveries (
        delivery_id TEXT PRIMARY KEY,
        received_at INTEGER NOT NULL
      );
      CREATE TABLE IF NOT EXISTS rate_hits (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        hit_at INTEGER NOT NULL
      );
      CREATE TABLE IF NOT EXISTS cron_fires (
        minute_key TEXT PRIMARY KEY,
        fired_at INTEGER NOT NULL
      );
      CREATE TABLE IF NOT EXISTS recent_events (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        ts INTEGER NOT NULL,
        kind TEXT NOT NULL,
        source TEXT NOT NULL DEFAULT '',
        delivery_id TEXT NOT NULL DEFAULT '',
        automation_id TEXT NOT NULL,
        repo TEXT NOT NULL,
        detail TEXT NOT NULL
      );
    `);
    for (const colDef of ["source TEXT NOT NULL DEFAULT ''", "delivery_id TEXT NOT NULL DEFAULT ''"]) {
      try {
        this.sql.exec(`ALTER TABLE recent_events ADD COLUMN ${colDef}`);
      } catch {
        // Column already exists.
      }
    }
  }

  checkAndRecordWebhook(
    deliveryId: string,
    nowMs: number,
    maxPerWindow: number,
    windowMs: number,
  ): GuardDecision {
    this.sql.exec("DELETE FROM deliveries WHERE received_at < ?", nowMs - SEVEN_DAYS_MS);
    this.sql.exec("DELETE FROM rate_hits WHERE hit_at < ?", nowMs - windowMs);

    const existing = this.sql
      .exec("SELECT delivery_id FROM deliveries WHERE delivery_id = ? LIMIT 1", deliveryId)
      .toArray();
    if (existing.length > 0) {
      return { allowed: false, reason: "duplicate" };
    }

    const countRows = this.sql.exec("SELECT COUNT(*) AS cnt FROM rate_hits").toArray();
    const currentCount = Number(countRows[0]?.cnt ?? 0);
    if (currentCount >= maxPerWindow) {
      return { allowed: false, reason: "rate_limited", count: currentCount };
    }

    this.sql.exec(
      "INSERT INTO deliveries (delivery_id, received_at) VALUES (?, ?)",
      deliveryId,
      nowMs,
    );
    this.sql.exec("INSERT INTO rate_hits (hit_at) VALUES (?)", nowMs);

    return { allowed: true, count: currentCount + 1 };
  }

  checkAndRecordCronTick(minuteKey: string, nowMs: number): GuardDecision {
    this.sql.exec("DELETE FROM cron_fires WHERE fired_at < ?", nowMs - SEVEN_DAYS_MS);
    const existing = this.sql
      .exec("SELECT minute_key FROM cron_fires WHERE minute_key = ? LIMIT 1", minuteKey)
      .toArray();
    if (existing.length > 0) {
      return { allowed: false, reason: "duplicate" };
    }
    this.sql.exec(
      "INSERT INTO cron_fires (minute_key, fired_at) VALUES (?, ?)",
      minuteKey,
      nowMs,
    );
    return { allowed: true };
  }

  recordEvent(
    nowMs: number,
    kind: IngressEventKind,
    automationId: string,
    repo: string,
    detail: string,
    source = "",
    deliveryId = "",
  ): void {
    this.sql.exec("DELETE FROM recent_events WHERE ts < ?", nowMs - SEVEN_DAYS_MS);
    this.sql.exec(
      "INSERT INTO recent_events (ts, kind, source, delivery_id, automation_id, repo, detail) VALUES (?, ?, ?, ?, ?, ?, ?)",
      nowMs,
      kind,
      source,
      deliveryId,
      automationId,
      repo,
      detail,
    );
    this.sql.exec(
      "DELETE FROM recent_events WHERE id NOT IN (SELECT id FROM recent_events ORDER BY id DESC LIMIT ?)",
      MAX_RECENT_EVENTS,
    );
  }

  getStats(limit = 50): IngressStats {
    const safeLimit = limit > 0 ? Math.min(limit, MAX_RECENT_EVENTS) : 50;
    const countRows = this.sql
      .exec("SELECT kind, COUNT(*) AS cnt FROM recent_events GROUP BY kind")
      .toArray();
    const counts = new Map<string, number>();
    for (const row of countRows) {
      counts.set(String(row.kind ?? ""), Number(row.cnt ?? 0));
    }

    const eventRows = this.sql
      .exec(
        "SELECT id, ts, kind, source, delivery_id, automation_id, repo, detail FROM recent_events ORDER BY id DESC LIMIT ?",
        safeLimit,
      )
      .toArray();

    const recentEvents: IngressEvent[] = eventRows.map((row) => ({
      id: Number(row.id ?? 0),
      ts: Number(row.ts ?? 0),
      kind: String(row.kind ?? "webhook_dispatched") as IngressEventKind,
      source: String(row.source ?? ""),
      deliveryId: String(row.delivery_id ?? ""),
      automationId: String(row.automation_id ?? ""),
      repo: String(row.repo ?? ""),
      detail: String(row.detail ?? ""),
    }));

    return {
      totalDispatched: counts.get("webhook_dispatched") ?? 0,
      totalDuplicates: counts.get("webhook_duplicate") ?? 0,
      totalRateLimited: counts.get("webhook_rate_limited") ?? 0,
      totalRejected: counts.get("webhook_rejected") ?? 0,
      totalIgnored: counts.get("webhook_ignored") ?? 0,
      totalCronDispatched: counts.get("cron_dispatched") ?? 0,
      recentEvents,
    };
  }
}

export class IngressGuardDO extends DurableObject<Env> {
  private readonly store: IngressGuardStore;

  constructor(ctx: DurableObjectState, env: Env) {
    super(ctx, env);
    this.store = new IngressGuardStore(this.ctx.storage.sql);
    ctx.blockConcurrencyWhile(async () => {
      this.store.initSchema();
    });
  }

  async checkAndRecordWebhook(
    deliveryId: string,
    nowMs: number,
    maxPerWindow: number,
    windowMs: number,
  ): Promise<GuardDecision> {
    return this.store.checkAndRecordWebhook(deliveryId, nowMs, maxPerWindow, windowMs);
  }

  async checkAndRecordCronTick(minuteKey: string, nowMs: number): Promise<GuardDecision> {
    return this.store.checkAndRecordCronTick(minuteKey, nowMs);
  }

  async recordEvent(
    nowMs: number,
    kind: IngressEventKind,
    automationId: string,
    repo: string,
    detail: string,
    source = "",
    deliveryId = "",
  ): Promise<void> {
    this.store.recordEvent(nowMs, kind, automationId, repo, detail, source, deliveryId);
  }

  async getStats(limit = 50): Promise<IngressStats> {
    return this.store.getStats(limit);
  }
}
