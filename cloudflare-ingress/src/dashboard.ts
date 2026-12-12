function escapeHTML(raw: string): string {
  return raw
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

export function renderDashboardHTML(factoryName: string, controlRepo: string, operatorEmail: string): string {
  const safeFactory = escapeHTML(factoryName || "open-software-factory");
  const safeRepo = escapeHTML(controlRepo || "");
  const safeEmail = escapeHTML(operatorEmail || "operator");
  const actionsHref = /^[^/\s]+\/[^/\s]+$/.test(controlRepo)
    ? `https://github.com/${encodeURI(controlRepo)}/actions/workflows/factory-dispatch.yml`
    : "https://github.com";

  return `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>${safeFactory} — Operations Overview</title>
  <link rel="icon" type="image/svg+xml" href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 64 64'%3E%3Crect x='1' y='1' width='62' height='62' rx='12' fill='%23111214'/%3E%3Cpath d='M40 14H14v36h36V24' fill='none' stroke='%23F4F3EF' stroke-width='4' stroke-linecap='butt'/%3E%3Cpath d='M32 50V32l9.5-9.5' fill='none' stroke='%23F4F3EF' stroke-width='4' stroke-linecap='butt'/%3E%3Crect x='44.2' y='12' width='7.8' height='7.8' fill='%23E86A2C'/%3E%3C/svg%3E" />
  <style>
    :root {
      --canvas: #F7F6F3;
      --surface: #FFFFFF;
      --surface-subtle: #FBFBFA;
      --border: #EAEAEA;
      --ink: #111111;
      --ink-body: #2F3437;
      --ink-muted: #787774;
      --green-bg: #EDF3EC;
      --green-fg: #346538;
      --blue-bg: #E1F3FE;
      --blue-fg: #1F6C9F;
      --yellow-bg: #FBF3DB;
      --yellow-fg: #956400;
      --red-bg: #FDEBEC;
      --red-fg: #9F2F2D;
      --neutral-bg: #EFEFED;
      --neutral-fg: #4F4E49;
      --sans: 'SF Pro Display', 'Geist Sans', 'Helvetica Neue', -apple-system, BlinkMacSystemFont, sans-serif;
      --serif: 'Instrument Serif', 'Newsreader', Georgia, serif;
      --mono: 'Geist Mono', 'SF Mono', 'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, monospace;
    }

    * { box-sizing: border-box; }
    html, body {
      margin: 0;
      padding: 0;
      background: var(--canvas);
      color: var(--ink-body);
      font-family: var(--sans);
      font-size: 14px;
      line-height: 1.6;
      -webkit-font-smoothing: antialiased;
    }

    a {
      color: var(--ink);
      text-decoration: none;
      border-bottom: 1px solid var(--border);
      transition: border-color 160ms ease;
    }
    a:hover { border-color: var(--ink); }

    .wrap {
      max-width: 1180px;
      margin: 0 auto;
      padding: 40px 24px 72px;
    }

    .topbar {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      justify-content: space-between;
      gap: 20px;
      padding-bottom: 24px;
      border-bottom: 1px solid var(--border);
      margin-bottom: 28px;
    }
    .title-lockup {
      display: flex;
      align-items: center;
      gap: 14px;
      margin-bottom: 8px;
    }
    .brand-mark {
      flex: 0 0 auto;
      display: block;
    }
    .title-group h1 {
      margin: 0;
      font-family: var(--serif);
      font-weight: 400;
      font-size: 38px;
      line-height: 1.05;
      letter-spacing: -0.02em;
      color: var(--ink);
    }
    .meta-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 10px;
      font-family: var(--mono);
      font-size: 12px;
      color: var(--ink-muted);
    }
    .controls {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 10px;
    }
    .btn {
      display: inline-flex;
      align-items: center;
      gap: 8px;
      padding: 7px 13px;
      border-radius: 5px;
      border: 1px solid var(--border);
      background: var(--surface);
      color: var(--ink);
      font-family: var(--sans);
      font-size: 13px;
      font-weight: 500;
      cursor: pointer;
      transition: transform 140ms ease, background 140ms ease, border-color 140ms ease;
    }
    .btn:hover { background: var(--surface-subtle); border-color: #D6D6D3; }
    .btn:active { transform: scale(0.98); }
    .btn-primary {
      background: var(--ink);
      color: #FFFFFF;
      border-color: var(--ink);
    }
    .btn-primary:hover { background: #333333; border-color: #333333; }
    .btn-primary kbd {
      background: rgba(255, 255, 255, 0.14);
      color: #FFFFFF;
      border-color: rgba(255, 255, 255, 0.22);
    }
    kbd {
      display: inline-block;
      padding: 0 5px;
      border: 1px solid var(--border);
      border-radius: 4px;
      background: var(--canvas);
      font-family: var(--mono);
      font-size: 11px;
      line-height: 1.5;
      color: var(--ink-muted);
    }

    .banner {
      display: none;
      margin-bottom: 20px;
      padding: 12px 16px;
      border-radius: 8px;
      border: 1px solid var(--border);
      background: var(--yellow-bg);
      color: var(--yellow-fg);
      font-size: 13px;
    }
    .banner.visible { display: block; }

    .kpi-grid {
      display: grid;
      grid-template-columns: repeat(4, minmax(0, 1fr));
      gap: 14px;
      margin-bottom: 24px;
    }
    .kpi-card {
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: 8px;
      padding: 18px 20px;
      transition: box-shadow 200ms ease;
    }
    .kpi-card:hover { box-shadow: 0 2px 8px rgba(0, 0, 0, 0.04); }
    .kpi-label {
      font-size: 11px;
      font-family: var(--mono);
      text-transform: uppercase;
      letter-spacing: 0.06em;
      color: var(--ink-muted);
      margin-bottom: 8px;
    }
    .kpi-value {
      font-family: var(--serif);
      font-size: 34px;
      line-height: 1.05;
      color: var(--ink);
      margin-bottom: 4px;
    }
    .kpi-sub {
      font-size: 12px;
      color: var(--ink-muted);
    }

    .main-grid {
      display: grid;
      grid-template-columns: 7fr 5fr;
      gap: 18px;
      margin-bottom: 18px;
    }
    .card {
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: 8px;
      padding: 22px 24px;
      transition: box-shadow 200ms ease;
    }
    .card:hover { box-shadow: 0 2px 8px rgba(0, 0, 0, 0.04); }
    .card-header {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      margin-bottom: 16px;
    }
    .card-title {
      margin: 0;
      font-size: 15px;
      font-weight: 600;
      color: var(--ink);
      letter-spacing: -0.01em;
    }
    .card-note {
      font-family: var(--mono);
      font-size: 11px;
      color: var(--ink-muted);
    }

    .toolbar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: 10px;
      margin-bottom: 14px;
    }
    .chips {
      display: flex;
      flex-wrap: wrap;
      gap: 6px;
    }
    .chip {
      padding: 3px 10px;
      border-radius: 9999px;
      border: 1px solid var(--border);
      background: var(--surface-subtle);
      color: var(--ink-muted);
      font-size: 12px;
      cursor: pointer;
    }
    .chip.active {
      background: var(--ink);
      color: #FFFFFF;
      border-color: var(--ink);
    }
    .search-input {
      padding: 5px 10px;
      border: 1px solid var(--border);
      border-radius: 6px;
      background: var(--surface-subtle);
      color: var(--ink);
      font-family: var(--sans);
      font-size: 12px;
      min-width: 180px;
    }
    .search-input:focus { outline: none; border-color: #B8B7B2; background: var(--surface); }

    table {
      width: 100%;
      border-collapse: collapse;
    }
    th {
      text-align: left;
      font-family: var(--mono);
      font-size: 11px;
      font-weight: 500;
      text-transform: uppercase;
      letter-spacing: 0.05em;
      color: var(--ink-muted);
      padding: 0 8px 10px 0;
      border-bottom: 1px solid var(--border);
    }
    td {
      padding: 11px 8px 11px 0;
      border-bottom: 1px solid var(--border);
      vertical-align: top;
      font-size: 13px;
    }
    tr:last-child td { border-bottom: none; }

    .mono { font-family: var(--mono); font-size: 12px; }
    .muted { color: var(--ink-muted); font-size: 12px; }

    .pill {
      display: inline-block;
      padding: 2px 8px;
      border-radius: 9999px;
      font-family: var(--mono);
      font-size: 10px;
      font-weight: 600;
      text-transform: uppercase;
      letter-spacing: 0.05em;
      white-space: nowrap;
    }
    .pill-green { background: var(--green-bg); color: var(--green-fg); }
    .pill-blue { background: var(--blue-bg); color: var(--blue-fg); }
    .pill-yellow { background: var(--yellow-bg); color: var(--yellow-fg); }
    .pill-red { background: var(--red-bg); color: var(--red-fg); }
    .pill-neutral { background: var(--neutral-bg); color: var(--neutral-fg); }

    .timeline-list, .feed-list {
      display: flex;
      flex-direction: column;
      gap: 0;
    }
    .list-row {
      display: flex;
      align-items: flex-start;
      justify-content: space-between;
      gap: 12px;
      padding: 10px 0;
      border-bottom: 1px solid var(--border);
    }
    .list-row:last-child { border-bottom: none; }
    .empty {
      padding: 20px 0;
      color: var(--ink-muted);
      font-size: 13px;
    }

    .reveal {
      opacity: 0;
      transform: translateY(12px);
      transition: opacity 600ms cubic-bezier(0.16, 1, 0.3, 1), transform 600ms cubic-bezier(0.16, 1, 0.3, 1);
    }
    .reveal.visible {
      opacity: 1;
      transform: translateY(0);
    }

    @media (max-width: 960px) {
      .kpi-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
      .main-grid { grid-template-columns: 1fr; }
    }
    @media (max-width: 520px) {
      .kpi-grid { grid-template-columns: 1fr; }
    }
  </style>
</head>
<body>
  <div class="wrap">
    <header class="topbar">
      <div class="title-group">
        <div class="title-lockup">
          <svg class="brand-mark" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="32" height="32" aria-hidden="true">
            <rect x="1" y="1" width="62" height="62" rx="12" fill="#111214" stroke="#26282C" stroke-width="1.5" />
            <path d="M 40 14 H 14 V 50 H 50 V 24" fill="none" stroke="#F4F3EF" stroke-width="4" stroke-linecap="butt" stroke-linejoin="miter" />
            <path d="M 32 50 V 32 L 41.5 22.5" fill="none" stroke="#F4F3EF" stroke-width="4" stroke-linecap="butt" stroke-linejoin="miter" />
            <rect x="44.2" y="12" width="7.8" height="7.8" fill="#E86A2C" />
          </svg>
          <h1>${safeFactory}</h1>
        </div>
        <div class="meta-row">
          <span>osfs/0.1</span>
          <span>/</span>
          <span>${safeRepo || "control-repo"}</span>
          <span>/</span>
          <span>${safeEmail}</span>
          <span>/</span>
          <span id="utc-clock">UTC --:--</span>
        </div>
      </div>
      <div class="controls">
        <button id="toggle-auto" class="btn" type="button">Auto-refresh: 30s</button>
        <button id="refresh-btn" class="btn btn-primary" type="button">Refresh <kbd>R</kbd></button>
        <a class="btn" href="${actionsHref}" target="_blank" rel="noopener noreferrer">Open GitHub Actions</a>
      </div>
    </header>

    <div id="error-banner" class="banner" role="status"></div>

    <section class="kpi-grid reveal" aria-label="Overview Metrics">
      <div class="kpi-card">
        <div class="kpi-label">Automations</div>
        <div class="kpi-value" id="kpi-automations">-</div>
        <div class="kpi-sub" id="kpi-automations-sub">Loading inventory</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">Scheduled Next 24h</div>
        <div class="kpi-value" id="kpi-scheduled">-</div>
        <div class="kpi-sub">UTC cron triggers</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">Active &amp; Waiting</div>
        <div class="kpi-value" id="kpi-active">-</div>
        <div class="kpi-sub" id="kpi-active-sub">Checking workflow queue</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">Recent Runs</div>
        <div class="kpi-value" id="kpi-recent">-</div>
        <div class="kpi-sub" id="kpi-recent-sub">Latest workflow dispatches</div>
      </div>
    </section>

    <section class="main-grid reveal">
      <div class="card">
        <div class="card-header">
          <h2 class="card-title">Automations</h2>
          <span class="card-note" id="auto-count-note"></span>
        </div>
        <div class="toolbar">
          <div class="chips" id="filter-chips">
            <button class="chip active" data-filter="all" type="button">All</button>
            <button class="chip" data-filter="enabled" type="button">Enabled</button>
            <button class="chip" data-filter="cron" type="button">Cron</button>
            <button class="chip" data-filter="github" type="button">GitHub</button>
            <button class="chip" data-filter="manual" type="button">Manual</button>
            <button class="chip" data-filter="disabled" type="button">Disabled</button>
          </div>
          <input id="search-input" class="search-input" type="search" placeholder="Filter by ID or repo..." aria-label="Filter automations" />
        </div>
        <div style="overflow-x:auto;">
          <table>
            <thead>
              <tr>
                <th>Automation</th>
                <th>Triggers</th>
                <th>Runtime</th>
                <th>Last Run</th>
              </tr>
            </thead>
            <tbody id="automations-body">
              <tr><td colspan="4" class="empty">Loading automations...</td></tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="card">
        <div class="card-header">
          <h2 class="card-title">Scheduled Today (Next 24h UTC)</h2>
          <span class="card-note" id="schedule-note"></span>
        </div>
        <div id="schedule-list" class="timeline-list">
          <div class="empty">Loading UTC schedule...</div>
        </div>
      </div>
    </section>

    <section class="main-grid reveal">
      <div class="card">
        <div class="card-header">
          <h2 class="card-title">Recent Runs</h2>
          <span class="card-note" id="runs-note"></span>
        </div>
        <div id="runs-list" class="feed-list">
          <div class="empty">Loading recent GitHub Actions runs...</div>
        </div>
      </div>

      <div class="card">
        <div class="card-header">
          <h2 class="card-title">Ingress Guard Activity</h2>
          <span class="card-note" id="ingress-note"></span>
        </div>
        <div id="ingress-list" class="feed-list">
          <div class="empty">Loading ingress telemetry...</div>
        </div>
      </div>
    </section>
  </div>

  <script>
    (() => {
      let currentData = null;
      let activeFilter = "all";
      let searchTerm = "";
      let autoRefresh = true;
      let timerId = null;

      function el(tag, className, text) {
        const node = document.createElement(tag);
        if (className) node.className = className;
        if (text !== undefined && text !== null) node.textContent = String(text);
        return node;
      }

      function safeGitHubLink(url, label) {
        if (typeof url === "string" && url.startsWith("https://github.com/")) {
          const a = el("a", "mono", label);
          a.href = url;
          a.target = "_blank";
          a.rel = "noopener noreferrer";
          return a;
        }
        return el("span", "mono", label);
      }

      function statusPill(status, conclusion) {
        const label = status === "completed" && conclusion ? conclusion : status === "waiting" ? "waiting approval" : status;
        let cls = "pill pill-neutral";
        if (label === "success") cls = "pill pill-green";
        else if (label === "in_progress" || label === "queued" || label === "requested") cls = "pill pill-blue";
        else if (label === "waiting approval") cls = "pill pill-yellow";
        else if (label === "failure" || label === "timed_out" || label === "cancelled") cls = "pill pill-red";
        return el("span", cls, label);
      }

      function relTime(isoOrMs) {
        const ts = typeof isoOrMs === "number" ? isoOrMs : Date.parse(isoOrMs);
        if (!Number.isFinite(ts)) return "-";
        const diffSec = Math.floor((Date.now() - ts) / 1000);
        if (diffSec < 60) return "just now";
        if (diffSec < 3600) return Math.floor(diffSec / 60) + "m ago";
        if (diffSec < 86400) return Math.floor(diffSec / 3600) + "h ago";
        return Math.floor(diffSec / 86400) + "d ago";
      }

      function countdown(iso) {
        const ts = Date.parse(iso);
        if (!Number.isFinite(ts)) return "-";
        const diffMin = Math.max(0, Math.round((ts - Date.now()) / 60000));
        if (diffMin < 60) return "in " + diffMin + "m";
        const h = Math.floor(diffMin / 60);
        const m = diffMin % 60;
        return m === 0 ? "in " + h + "h" : "in " + h + "h " + m + "m";
      }

      function formatTrigger(t) {
        if (t.type === "cron") return "cron: " + (t.cron || "");
        if (t.type === "github") return t.label ? t.event + " (" + t.label + ")" : (t.event || "github");
        return t.type;
      }

      function matchesFilter(a) {
        if (searchTerm) {
          const hay = (a.id + " " + a.repo + " " + a.runtime).toLowerCase();
          if (!hay.includes(searchTerm)) return false;
        }
        if (activeFilter === "all") return true;
        if (activeFilter === "enabled") return Boolean(a.enabled);
        if (activeFilter === "disabled") return !a.enabled;
        return Array.isArray(a.triggers) && a.triggers.some((t) => t.type === activeFilter);
      }

      function renderAutomations(data) {
        const tbody = document.getElementById("automations-body");
        tbody.textContent = "";
        const items = (data.automations || []).filter(matchesFilter);
        document.getElementById("auto-count-note").textContent = items.length + " shown";

        if (items.length === 0) {
          const tr = document.createElement("tr");
          const td = el("td", "empty", "No automations match the current filter.");
          td.colSpan = 4;
          tr.appendChild(td);
          tbody.appendChild(tr);
          return;
        }

        for (const a of items) {
          const tr = document.createElement("tr");

          const tdName = document.createElement("td");
          const titleLine = document.createElement("div");
          titleLine.appendChild(el("strong", "", a.id + " "));
          titleLine.appendChild(el("span", a.enabled ? "pill pill-green" : "pill pill-neutral", a.enabled ? "enabled" : "disabled"));
          tdName.appendChild(titleLine);
          tdName.appendChild(el("div", "muted mono", a.repo));
          if (a.approvalEnvironment) {
            tdName.appendChild(el("div", "muted", "Gate: " + a.approvalEnvironment));
          }

          const tdTrig = document.createElement("td");
          for (const t of a.triggers || []) {
            tdTrig.appendChild(el("div", "mono", formatTrigger(t)));
          }
          if (a.nextScheduledAt) {
            tdTrig.appendChild(el("div", "muted", "Next " + countdown(a.nextScheduledAt)));
          }

          const tdRt = document.createElement("td");
          tdRt.appendChild(el("div", "mono", a.runtime + " / " + a.harness));
          tdRt.appendChild(el("div", "muted", a.concurrency + " · " + a.timeout));

          const tdLast = document.createElement("td");
          if (a.lastRun) {
            const top = document.createElement("div");
            top.appendChild(statusPill(a.lastRun.status, a.lastRun.conclusion));
            tdLast.appendChild(top);
            const meta = document.createElement("div");
            meta.appendChild(safeGitHubLink(a.lastRun.htmlUrl, "#" + a.lastRun.runNumber));
            meta.appendChild(document.createTextNode(" · " + relTime(a.lastRun.createdAt)));
            tdLast.appendChild(meta);
          } else {
            tdLast.appendChild(el("span", "muted", "No runs recorded"));
          }

          tr.append(tdName, tdTrig, tdRt, tdLast);
          tbody.appendChild(tr);
        }
      }

      function renderSchedule(data) {
        const list = document.getElementById("schedule-list");
        list.textContent = "";
        const items = data.scheduledNext24h || [];
        document.getElementById("schedule-note").textContent = items.length + " upcoming";

        if (items.length === 0) {
          list.appendChild(el("div", "empty", "No UTC cron runs scheduled in the next 24 hours."));
          return;
        }

        for (const s of items.slice(0, 20)) {
          const row = el("div", "list-row");
          const left = document.createElement("div");
          left.appendChild(el("div", "", s.automationId));
          left.appendChild(el("div", "muted mono", s.cron + " · " + s.runtime));

          const right = document.createElement("div");
          right.style.textAlign = "right";
          right.appendChild(el("div", "mono", s.scheduledAt.slice(11, 16) + " UTC"));
          right.appendChild(el("div", "muted", countdown(s.scheduledAt)));
          row.append(left, right);
          list.appendChild(row);
        }
      }

      function renderRuns(data) {
        const list = document.getElementById("runs-list");
        list.textContent = "";
        const runs = data.recentRuns || [];
        document.getElementById("runs-note").textContent = runs.length + " fetched";

        if (runs.length === 0) {
          list.appendChild(el("div", "empty", data.githubError ? "GitHub Actions unavailable." : "No workflow runs recorded yet."));
          return;
        }

        for (const r of runs.slice(0, 15)) {
          const row = el("div", "list-row");
          const left = document.createElement("div");
          const head = document.createElement("div");
          head.appendChild(safeGitHubLink(r.htmlUrl, "#" + r.runNumber + " " + (r.title || "workflow run")));
          left.appendChild(head);
          left.appendChild(el("div", "muted", (r.durationSec ? r.durationSec + "s · " : "") + relTime(r.createdAt)));

          const right = document.createElement("div");
          right.appendChild(statusPill(r.status, r.conclusion));
          row.append(left, right);
          list.appendChild(row);
        }
      }

      function renderIngress(data) {
        const list = document.getElementById("ingress-list");
        list.textContent = "";
        const ing = data.ingress || { totalDispatched: 0, totalDuplicates: 0, totalRateLimited: 0, totalCronDispatched: 0, recentEvents: [] };
        document.getElementById("ingress-note").textContent =
          ing.totalDispatched + " dispatched · " + ing.totalDuplicates + " deduped · " + ing.totalRateLimited + " limited";

        const events = ing.recentEvents || [];
        if (events.length === 0) {
          list.appendChild(el("div", "empty", "No recent webhook or cron dispatches recorded."));
          return;
        }
        for (const ev of events.slice(0, 15)) {
          const row = el("div", "list-row");
          const left = document.createElement("div");
          left.appendChild(el("div", "mono", ev.automationId + " · " + ev.repo));
          left.appendChild(el("div", "muted", ev.detail));

          const right = document.createElement("div");
          right.style.textAlign = "right";
          let cls = "pill pill-neutral";
          if (ev.kind === "webhook_dispatched" || ev.kind === "cron_dispatched") cls = "pill pill-green";
          else if (ev.kind === "webhook_rate_limited") cls = "pill pill-red";
          right.appendChild(el("span", cls, ev.kind.replace("webhook_", "").replace("_", " ")));
          right.appendChild(el("div", "muted", relTime(ev.ts)));
          row.append(left, right);
          list.appendChild(row);
        }
      }

      function renderAll(data) {
        currentData = data;
        document.getElementById("utc-clock").textContent = "UTC " + (data.generatedAt || "").slice(11, 16);

        const banner = document.getElementById("error-banner");
        if (data.githubError) {
          banner.textContent = "GitHub Actions warning: " + data.githubError;
          banner.classList.add("visible");
        } else {
          banner.textContent = "";
          banner.classList.remove("visible");
        }

        const c = data.counts;
        document.getElementById("kpi-automations").textContent = String(c.automationsEnabled) + "/" + String(c.automationsTotal);
        document.getElementById("kpi-automations-sub").textContent = String(c.automationsEnabled) + " enabled across factory";
        document.getElementById("kpi-scheduled").textContent = String(c.scheduledNext24h);
        document.getElementById("kpi-active").textContent = String(c.activeRuns + c.waitingApprovalRuns);
        document.getElementById("kpi-active-sub").textContent = c.waitingApprovalRuns + " waiting approval · " + c.activeRuns + " running";
        document.getElementById("kpi-recent").textContent = String(c.recentRuns);

        renderAutomations(data);
        renderSchedule(data);
        renderRuns(data);
        renderIngress(data);
      }

      async function loadOverview() {
        try {
          const resp = await fetch("/api/overview", { headers: { Accept: "application/json" } });
          if (!resp.ok) throw new Error("Overview HTTP " + resp.status);
          const data = await resp.json();
          renderAll(data);
        } catch (err) {
          const banner = document.getElementById("error-banner");
          banner.textContent = "Failed to refresh overview: " + (err && err.message ? err.message : String(err));
          banner.classList.add("visible");
        }
      }

      document.getElementById("filter-chips").addEventListener("click", (e) => {
        const btn = e.target.closest("[data-filter]");
        if (!btn) return;
        activeFilter = btn.getAttribute("data-filter") || "all";
        for (const elBtn of document.querySelectorAll("#filter-chips .chip")) {
          elBtn.classList.toggle("active", elBtn === btn);
        }
        if (currentData) renderAutomations(currentData);
      });

      document.getElementById("search-input").addEventListener("input", (e) => {
        searchTerm = (e.target.value || "").trim().toLowerCase();
        if (currentData) renderAutomations(currentData);
      });

      document.getElementById("refresh-btn").addEventListener("click", () => { void loadOverview(); });

      document.getElementById("toggle-auto").addEventListener("click", (e) => {
        autoRefresh = !autoRefresh;
        e.target.textContent = autoRefresh ? "Auto-refresh: 30s" : "Auto-refresh: Off";
        if (timerId) clearInterval(timerId);
        if (autoRefresh) timerId = setInterval(() => { void loadOverview(); }, 30000);
      });

      window.addEventListener("keydown", (e) => {
        if ((e.key === "r" || e.key === "R") && !e.metaKey && !e.ctrlKey && document.activeElement?.tagName !== "INPUT") {
          void loadOverview();
        }
      });

      const observer = new IntersectionObserver((entries) => {
        entries.forEach((entry, idx) => {
          if (entry.isIntersecting) {
            entry.target.style.transitionDelay = String(idx * 80) + "ms";
            entry.target.classList.add("visible");
            observer.unobserve(entry.target);
          }
        });
      }, { threshold: 0.05 });
      document.querySelectorAll(".reveal").forEach((elNode) => observer.observe(elNode));

      void loadOverview();
      timerId = setInterval(() => { void loadOverview(); }, 30000);
    })();
  </script>
</body>
</html>`;
}
