import { DurableObject } from "cloudflare:workers";
import type { Env, GuardDecision } from "./types.js";

const SEVEN_DAYS_MS = 7 * 24 * 60 * 60 * 1000;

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
    `);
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
}
