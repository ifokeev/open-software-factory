import type { ManifestCron, ScheduledRunItem } from "./types.js";

function matchField(field: string, value: number, min: number, max: number, allow7As0 = false): boolean {
  const parts = field.split(",");
  for (const rawPart of parts) {
    const part = rawPart.trim();
    if (!part) return false;

    const [rangeStr, stepStr] = part.split("/");
    const step = stepStr !== undefined ? Number(stepStr) : 1;
    if (!Number.isInteger(step) || step <= 0) return false;

    let start = min;
    let end = max;
    if (rangeStr !== "*") {
      if (rangeStr.includes("-")) {
        const [aStr, bStr] = rangeStr.split("-");
        start = Number(aStr);
        end = Number(bStr);
      } else {
        start = Number(rangeStr);
        end = start;
      }
      if (!Number.isInteger(start) || !Number.isInteger(end)) return false;
      if (allow7As0) {
        if (start === 7 && end === 7) {
          start = 0;
          end = 0;
        }
      }
      if (start < min || end > max || start > end) return false;
    }

    for (let v = start; v <= end; v += step) {
      const normalized = allow7As0 && v === 7 ? 0 : v;
      if (normalized === value) return true;
    }
  }
  return false;
}

/**
 * Evaluates a standard 5-field UTC cron expression (`minute hour dom month dow`)
 * against a UTC Date.
 */
export function matchesCronUTC(expr: string, date: Date): boolean {
  const fields = expr.trim().split(/\s+/);
  if (fields.length !== 5) return false;

  const [minF, hourF, domF, monthF, dowF] = fields;
  const minute = date.getUTCMinutes();
  const hour = date.getUTCHours();
  const dom = date.getUTCDate();
  const month = date.getUTCMonth() + 1;
  const dow = date.getUTCDay();

  if (!matchField(minF, minute, 0, 59)) return false;
  if (!matchField(hourF, hour, 0, 23)) return false;
  if (!matchField(monthF, month, 1, 12)) return false;

  const domWildcard = domF.trim() === "*";
  const dowWildcard = dowF.trim() === "*";
  const domMatches = matchField(domF, dom, 1, 31);
  const dowMatches = matchField(dowF, dow, 0, 7, true);

  // Standard Vixie cron: if both DOM and DOW are restricted, either matching triggers.
  if (!domWildcard && !dowWildcard) {
    return domMatches || dowMatches;
  }
  return domMatches && dowMatches;
}

export function utcMinuteKey(date: Date): string {
  return date.toISOString().slice(0, 16) + "Z";
}

/**
 * Computes chronological upcoming UTC cron executions within [nextMinute, now + windowHours].
 */
export function upcomingCronRunsUTC(
  cronJobs: ManifestCron[],
  now: Date,
  windowHours = 24,
  maxItems = 100,
): ScheduledRunItem[] {
  if (cronJobs.length === 0 || windowHours <= 0 || maxItems <= 0) {
    return [];
  }

  const startMs = Math.floor(now.getTime() / 60_000) * 60_000 + 60_000;
  const totalMinutes = Math.floor(windowHours * 60);
  const items: ScheduledRunItem[] = [];

  for (let m = 0; m < totalMinutes && items.length < maxItems; m++) {
    const candidate = new Date(startMs + m * 60_000);
    for (const job of cronJobs) {
      if (matchesCronUTC(job.cron, candidate)) {
        items.push({
          automationId: job.automationId,
          project: job.project,
          repo: job.repo,
          runtime: job.runtime,
          cron: job.cron,
          scheduledAt: candidate.toISOString(),
        });
        if (items.length >= maxItems) {
          break;
        }
      }
    }
  }
  return items;
}
