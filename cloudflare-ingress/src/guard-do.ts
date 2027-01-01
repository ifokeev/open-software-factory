import { DurableObject } from "cloudflare:workers";
import type {
  Env,
  GuardDecision,
  IngressEvent,
  IngressEventKind,
  IngressStats,
  ManifestRetry,
  OperationalState,
  ReceiptOutcome,
  ReceiptSummary,
  ReceiptSummaryInput,
  WorkItemGuardDecision,
  WorkItemState,
} from "./types.js";

const SEVEN_DAYS_MS = 7 * 24 * 60 * 60 * 1000;
const NINETY_DAYS_MS = 90 * 24 * 60 * 60 * 1000;
const ONE_DAY_MS = 24 * 60 * 60 * 1000;
const MAX_RECENT_EVENTS = 200;
const MAX_WORK_ITEMS = 500;
const MAX_RECEIPT_SUMMARIES = 500;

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
      CREATE TABLE IF NOT EXISTS work_items (
        item_key TEXT PRIMARY KEY,
        automation_id TEXT NOT NULL,
        repo TEXT NOT NULL,
        attempts INTEGER NOT NULL DEFAULT 0,
        consecutive_failures INTEGER NOT NULL DEFAULT 0,
        cooldown_until INTEGER NOT NULL DEFAULT 0,
        circuit_open INTEGER NOT NULL DEFAULT 0,
        pr_number INTEGER NOT NULL DEFAULT 0,
        last_receipt_sha TEXT NOT NULL DEFAULT '',
        last_outcome TEXT NOT NULL DEFAULT '',
        updated_at INTEGER NOT NULL
      );
      CREATE TABLE IF NOT EXISTS receipt_summaries (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        ts INTEGER NOT NULL,
        automation_id TEXT NOT NULL,
        repo TEXT NOT NULL,
        item_key TEXT NOT NULL,
        harness TEXT NOT NULL,
        outcome TEXT NOT NULL,
        checks_passed INTEGER NOT NULL DEFAULT 0,
        checks_failed INTEGER NOT NULL DEFAULT 0,
        review_verdict TEXT NOT NULL DEFAULT '',
        duration_ms INTEGER NOT NULL DEFAULT 0,
        pr_number INTEGER NOT NULL DEFAULT 0,
        receipt_sha256 TEXT NOT NULL DEFAULT ''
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

  checkWorkItemGuard(itemKey: string, nowMs: number, policy?: ManifestRetry): WorkItemGuardDecision {
    const rows = this.sql
      .exec(
        "SELECT attempts, consecutive_failures, cooldown_until, circuit_open FROM work_items WHERE item_key = ? LIMIT 1",
        itemKey,
      )
      .toArray();
    if (rows.length === 0) {
      return { allowed: true, attempts: 0, consecutiveFailures: 0 };
    }
    const row = rows[0];
    const attempts = Number(row.attempts ?? 0);
    const consecutiveFailures = Number(row.consecutive_failures ?? 0);
    const cooldownUntil = Number(row.cooldown_until ?? 0);
    const circuitOpen = Number(row.circuit_open ?? 0) !== 0;

    if (circuitOpen) {
      return {
        allowed: false,
        reason: "circuit_open",
        attempts,
        consecutiveFailures,
        cooldownUntil: cooldownUntil > 0 ? cooldownUntil : undefined,
      };
    }
    if (cooldownUntil > nowMs) {
      return {
        allowed: false,
        reason: "cooldown",
        attempts,
        consecutiveFailures,
        cooldownUntil,
      };
    }
    if (policy?.maxAttempts && policy.maxAttempts > 0 && attempts >= policy.maxAttempts) {
      return {
        allowed: false,
        reason: "max_attempts",
        attempts,
        consecutiveFailures,
      };
    }
    return { allowed: true, attempts, consecutiveFailures };
  }

  recordWorkItemAttempt(itemKey: string, automationId: string, repo: string, nowMs: number): void {
    const rows = this.sql
      .exec("SELECT attempts FROM work_items WHERE item_key = ? LIMIT 1", itemKey)
      .toArray();
    if (rows.length === 0) {
      this.sql.exec(
        "INSERT INTO work_items (item_key, automation_id, repo, attempts, consecutive_failures, cooldown_until, circuit_open, pr_number, last_receipt_sha, last_outcome, updated_at) VALUES (?, ?, ?, 1, 0, 0, 0, 0, '', '', ?)",
        itemKey,
        automationId,
        repo,
        nowMs,
      );
    } else {
      const nextAttempts = Number(rows[0].attempts ?? 0) + 1;
      this.sql.exec(
        "UPDATE work_items SET attempts = ?, updated_at = ? WHERE item_key = ?",
        nextAttempts,
        nowMs,
        itemKey,
      );
    }
    this.sql.exec(
      "DELETE FROM work_items WHERE item_key NOT IN (SELECT item_key FROM work_items ORDER BY updated_at DESC LIMIT ?)",
      MAX_WORK_ITEMS,
    );
  }

  recordReceiptSummary(input: ReceiptSummaryInput, nowMs: number, policy?: ManifestRetry): WorkItemState {
    this.sql.exec("DELETE FROM receipt_summaries WHERE ts < ?", nowMs - NINETY_DAYS_MS);
    this.sql.exec(
      "INSERT INTO receipt_summaries (ts, automation_id, repo, item_key, harness, outcome, checks_passed, checks_failed, review_verdict, duration_ms, pr_number, receipt_sha256) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
      nowMs,
      input.automationId,
      input.repo,
      input.itemKey,
      input.harness,
      input.outcome,
      input.checksPassed,
      input.checksFailed,
      input.reviewVerdict,
      input.durationMs,
      input.prNumber,
      input.receiptSha256,
    );
    this.sql.exec(
      "DELETE FROM receipt_summaries WHERE id NOT IN (SELECT id FROM receipt_summaries ORDER BY id DESC LIMIT ?)",
      MAX_RECEIPT_SUMMARIES,
    );

    const existingRows = this.sql
      .exec(
        "SELECT attempts, consecutive_failures, pr_number FROM work_items WHERE item_key = ? LIMIT 1",
        input.itemKey,
      )
      .toArray();
    const existingAttempts = existingRows.length > 0 ? Number(existingRows[0].attempts ?? 0) : 0;
    const prevFailures = existingRows.length > 0 ? Number(existingRows[0].consecutive_failures ?? 0) : 0;
    const prevPR = existingRows.length > 0 ? Number(existingRows[0].pr_number ?? 0) : 0;

    const attempts = existingAttempts > 0 ? existingAttempts : 1;
    const prNumber = input.prNumber > 0 ? input.prNumber : prevPR;

    let consecutiveFailures = 0;
    let cooldownUntil = 0;
    let circuitOpen = false;

    if (input.outcome !== "success") {
      consecutiveFailures = prevFailures + 1;
      if (policy?.cooldownMs && policy.cooldownMs > 0) {
        const exponent = Math.min(consecutiveFailures - 1, 4);
        const backoffMs = Math.min(policy.cooldownMs * Math.pow(2, exponent), ONE_DAY_MS);
        cooldownUntil = nowMs + backoffMs;
      }
      if (policy?.circuitBreakerThreshold && policy.circuitBreakerThreshold > 0) {
        circuitOpen = consecutiveFailures >= policy.circuitBreakerThreshold;
      }
    }

    if (existingRows.length === 0) {
      this.sql.exec(
        "INSERT INTO work_items (item_key, automation_id, repo, attempts, consecutive_failures, cooldown_until, circuit_open, pr_number, last_receipt_sha, last_outcome, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
        input.itemKey,
        input.automationId,
        input.repo,
        attempts,
        consecutiveFailures,
        cooldownUntil,
        circuitOpen ? 1 : 0,
        prNumber,
        input.receiptSha256,
        input.outcome,
        nowMs,
      );
    } else {
      this.sql.exec(
        "UPDATE work_items SET attempts = ?, consecutive_failures = ?, cooldown_until = ?, circuit_open = ?, pr_number = ?, last_receipt_sha = ?, last_outcome = ?, updated_at = ? WHERE item_key = ?",
        attempts,
        consecutiveFailures,
        cooldownUntil,
        circuitOpen ? 1 : 0,
        prNumber,
        input.receiptSha256,
        input.outcome,
        nowMs,
        input.itemKey,
      );
    }

    return {
      itemKey: input.itemKey,
      automationId: input.automationId,
      repo: input.repo,
      attempts,
      consecutiveFailures,
      cooldownUntil,
      circuitOpen,
      prNumber,
      lastReceiptSha: input.receiptSha256,
      lastOutcome: input.outcome,
      updatedAt: nowMs,
    };
  }

  resetWorkItem(itemKey: string, nowMs: number): boolean {
    const rows = this.sql
      .exec("SELECT item_key FROM work_items WHERE item_key = ? LIMIT 1", itemKey)
      .toArray();
    if (rows.length === 0) {
      return false;
    }
    this.sql.exec(
      "UPDATE work_items SET consecutive_failures = 0, cooldown_until = 0, circuit_open = 0, updated_at = ? WHERE item_key = ?",
      nowMs,
      itemKey,
    );
    return true;
  }

  getOperationalState(limit = 50): OperationalState {
    const safeLimit = limit > 0 ? Math.min(limit, 200) : 50;
    const itemRows = this.sql
      .exec(
        "SELECT item_key, automation_id, repo, attempts, consecutive_failures, cooldown_until, circuit_open, pr_number, last_receipt_sha, last_outcome, updated_at FROM work_items ORDER BY updated_at DESC LIMIT ?",
        safeLimit,
      )
      .toArray();
    const receiptRows = this.sql
      .exec(
        "SELECT id, ts, automation_id, repo, item_key, harness, outcome, checks_passed, checks_failed, review_verdict, duration_ms, pr_number, receipt_sha256 FROM receipt_summaries ORDER BY id DESC LIMIT ?",
        safeLimit,
      )
      .toArray();

    const workItems: WorkItemState[] = itemRows.map((r) => ({
      itemKey: String(r.item_key ?? ""),
      automationId: String(r.automation_id ?? ""),
      repo: String(r.repo ?? ""),
      attempts: Number(r.attempts ?? 0),
      consecutiveFailures: Number(r.consecutive_failures ?? 0),
      cooldownUntil: Number(r.cooldown_until ?? 0),
      circuitOpen: Number(r.circuit_open ?? 0) !== 0,
      prNumber: Number(r.pr_number ?? 0),
      lastReceiptSha: String(r.last_receipt_sha ?? ""),
      lastOutcome: String(r.last_outcome ?? ""),
      updatedAt: Number(r.updated_at ?? 0),
    }));

    const recentReceipts: ReceiptSummary[] = receiptRows.map((r) => ({
      id: Number(r.id ?? 0),
      ts: Number(r.ts ?? 0),
      automationId: String(r.automation_id ?? ""),
      repo: String(r.repo ?? ""),
      itemKey: String(r.item_key ?? ""),
      harness: String(r.harness ?? ""),
      outcome: String(r.outcome ?? "success") as ReceiptOutcome,
      checksPassed: Number(r.checks_passed ?? 0),
      checksFailed: Number(r.checks_failed ?? 0),
      reviewVerdict: String(r.review_verdict ?? ""),
      durationMs: Number(r.duration_ms ?? 0),
      prNumber: Number(r.pr_number ?? 0),
      receiptSha256: String(r.receipt_sha256 ?? ""),
    }));

    const openCircuits = workItems.filter((w) => w.circuitOpen).length;
    return { workItems, recentReceipts, openCircuits };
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

  async checkWorkItemGuard(itemKey: string, nowMs: number, policy?: ManifestRetry): Promise<WorkItemGuardDecision> {
    return this.store.checkWorkItemGuard(itemKey, nowMs, policy);
  }

  async recordWorkItemAttempt(itemKey: string, automationId: string, repo: string, nowMs: number): Promise<void> {
    this.store.recordWorkItemAttempt(itemKey, automationId, repo, nowMs);
  }

  async recordReceiptSummary(input: ReceiptSummaryInput, nowMs: number, policy?: ManifestRetry): Promise<WorkItemState> {
    return this.store.recordReceiptSummary(input, nowMs, policy);
  }

  async resetWorkItem(itemKey: string, nowMs: number): Promise<boolean> {
    return this.store.resetWorkItem(itemKey, nowMs);
  }

  async getOperationalState(limit = 50): Promise<OperationalState> {
    return this.store.getOperationalState(limit);
  }
}
