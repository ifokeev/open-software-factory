function escapeHTML(raw: string): string {
  return raw
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

export function renderDashboardHTML(
  factoryName: string,
  controlRepo: string,
  operatorEmail: string,
  specSha256 = "",
): string {
  const safeFactory = escapeHTML(factoryName || "open-software-factory");
  const safeRepo = escapeHTML(controlRepo || "");
  const safeEmail = escapeHTML(operatorEmail || "operator");
  const safeSpecShort = escapeHTML(specSha256 ? specSha256.slice(0, 8) : "");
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
      /* Semantic M3-inspired surface & ink roles tuned to Open Software Factory */
      --surface-canvas: #F7F6F3;
      --surface-container: #FFFFFF;
      --surface-container-low: #FBFBFA;
      --surface-container-high: #EFEEE9;
      --outline: #D6D5D0;
      --outline-variant: #EAEAEA;
      --primary: #111214;
      --on-primary: #FFFFFF;
      --accent: #E86A2C;
      --ink-body: #2F3437;
      --ink-muted: #6E6D6A;

      /* Status semantic containers */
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

      /* 4dp / 8dp spacing scale */
      --space-1: 4px;
      --space-2: 8px;
      --space-3: 12px;
      --space-4: 16px;
      --space-6: 24px;
      --space-8: 32px;

      /* Typography */
      --sans: 'SF Pro Display', 'Geist Sans', 'Helvetica Neue', -apple-system, BlinkMacSystemFont, sans-serif;
      --serif: 'Instrument Serif', 'Newsreader', Georgia, serif;
      --mono: 'Geist Mono', 'SF Mono', 'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, monospace;
    }

    *, *::before, *::after { box-sizing: border-box; }
    html, body {
      margin: 0;
      padding: 0;
      background: var(--surface-canvas);
      color: var(--ink-body);
      font-family: var(--sans);
      font-size: 14px;
      line-height: 1.5;
      -webkit-font-smoothing: antialiased;
    }

    a:not(.btn) {
      color: var(--primary);
      text-decoration: none;
      border-bottom: 1px solid var(--outline-variant);
      transition: border-color 160ms ease;
    }
    a:not(.btn):hover { border-color: var(--primary); }
    a:not(.btn):focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: 2px;
      border-radius: 2px;
    }

    .wrap {
      max-width: 1184px;
      margin: 0 auto;
      padding: var(--space-8) var(--space-6) 64px;
    }

    .topbar {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      justify-content: space-between;
      gap: var(--space-4);
      padding-bottom: var(--space-6);
      border-bottom: 1px solid var(--outline-variant);
      margin-bottom: var(--space-6);
    }
    .title-lockup {
      display: flex;
      align-items: center;
      gap: var(--space-3);
      margin-bottom: var(--space-2);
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
      color: var(--primary);
    }
    .meta-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      font-family: var(--mono);
      font-size: 12px;
      color: var(--ink-muted);
      font-variant-numeric: tabular-nums;
    }

    /* M3 40px button system: uniform height + state layers + 8dp separation */
    .controls {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }
    .btn {
      position: relative;
      overflow: hidden;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: var(--space-2);
      height: 40px;
      padding: 0 var(--space-4);
      margin: 0;
      border-radius: 8px;
      border: 1px solid var(--outline);
      background: var(--surface-container);
      color: var(--primary);
      font-family: var(--sans);
      font-size: 13px;
      font-weight: 500;
      line-height: 1;
      text-decoration: none;
      white-space: nowrap;
      vertical-align: middle;
      appearance: none;
      -webkit-appearance: none;
      cursor: pointer;
      user-select: none;
      transition: transform 140ms cubic-bezier(0.2, 0, 0, 1), border-color 160ms ease, background-color 160ms ease;
    }
    .btn::after {
      content: "";
      position: absolute;
      inset: 0;
      background: currentColor;
      opacity: 0;
      pointer-events: none;
      transition: opacity 150ms cubic-bezier(0.2, 0, 0, 1);
    }
    .btn:hover::after { opacity: 0.08; }
    .btn:focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: 2px;
    }
    .btn:focus-visible::after { opacity: 0.10; }
    .btn:active { transform: scale(0.98); }
    .btn:active::after { opacity: 0.12; }

    /* Level 1: Filled Primary */
    .btn-filled {
      background: var(--primary);
      color: var(--on-primary);
      border-color: var(--primary);
    }
    /* Level 2: Filled Tonal (for active state toggle) */
    .btn-tonal {
      background: var(--surface-container-high);
      color: var(--primary);
      border-color: var(--outline-variant);
    }
    /* Level 3: Outlined (for secondary navigation & inactive toggle) */
    .btn-outlined {
      background: var(--surface-container);
      color: var(--primary);
      border-color: var(--outline);
    }

    .btn-icon {
      width: 15px;
      height: 15px;
      flex: 0 0 auto;
    }
    .status-dot {
      width: 7px;
      height: 7px;
      border-radius: 50%;
      background: var(--green-fg);
      flex: 0 0 auto;
      transition: background-color 160ms ease;
    }
    .btn[aria-pressed="false"] .status-dot {
      background: var(--ink-muted);
    }
    .btn kbd {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      height: 20px;
      min-width: 20px;
      padding: 0 5px;
      border: 1px solid rgba(255, 255, 255, 0.24);
      border-radius: 4px;
      background: rgba(255, 255, 255, 0.14);
      font-family: var(--mono);
      font-size: 11px;
      line-height: 1;
      color: var(--on-primary);
    }

    .banner {
      display: none;
      align-items: center;
      gap: var(--space-3);
      margin-bottom: var(--space-4);
      padding: var(--space-3) var(--space-4);
      border-radius: 8px;
      border: 1px solid #EDE0B8;
      background: var(--yellow-bg);
      color: var(--yellow-fg);
      font-size: 13px;
      line-height: 1.4;
    }
    .banner.visible { display: flex; }
    .banner svg { flex: 0 0 auto; }

    /* KPI Bento Row */
    .kpi-grid {
      display: grid;
      grid-template-columns: repeat(4, minmax(0, 1fr));
      gap: var(--space-4);
      margin-bottom: var(--space-6);
    }
    .kpi-card {
      background: var(--surface-container);
      border: 1px solid var(--outline-variant);
      border-radius: 8px;
      padding: var(--space-4) 20px;
      transition: box-shadow 200ms ease, border-color 200ms ease;
    }
    .kpi-card:hover {
      border-color: var(--outline);
      box-shadow: 0 2px 8px rgba(0, 0, 0, 0.04);
    }
    .kpi-label {
      font-size: 11px;
      font-family: var(--mono);
      text-transform: uppercase;
      letter-spacing: 0.06em;
      color: var(--ink-muted);
      margin-bottom: var(--space-2);
    }
    .kpi-value {
      font-family: var(--serif);
      font-size: 36px;
      line-height: 1.05;
      color: var(--primary);
      font-variant-numeric: tabular-nums;
      margin-bottom: var(--space-1);
    }
    .kpi-sub {
      font-size: 12px;
      color: var(--ink-muted);
      font-variant-numeric: tabular-nums;
    }

    /* Asymmetric 7fr / 5fr Workspace Grid & 2-col Infrastructure Grid */
    .split-grid {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: var(--space-4);
      margin-bottom: var(--space-4);
    }
    .main-grid {
      display: grid;
      grid-template-columns: 7fr 5fr;
      gap: var(--space-4);
      margin-bottom: var(--space-4);
    }
    .manifest-strip {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 8px 14px;
      margin-bottom: var(--space-4);
      padding: 11px 20px;
      background: var(--surface-container);
      border: 1px solid var(--outline-variant);
      border-radius: 8px;
      font-family: var(--mono);
      font-size: 12px;
      color: var(--ink-muted);
      font-variant-numeric: tabular-nums;
    }
    .manifest-strip-item strong {
      color: var(--primary);
      font-weight: 600;
    }
    .manifest-strip-dot {
      color: var(--outline);
    }
    .inventory-grid {
      display: grid;
      grid-template-columns: repeat(3, minmax(0, 1fr));
      gap: var(--space-6);
    }
    .inventory-col + .inventory-col {
      border-left: 1px solid var(--outline-variant);
      padding-left: var(--space-6);
    }
    .inventory-heading {
      font-family: var(--mono);
      font-size: 11px;
      font-weight: 500;
      text-transform: uppercase;
      letter-spacing: 0.05em;
      color: var(--ink-muted);
      margin-bottom: var(--space-3);
    }
    .pill-row {
      display: flex;
      flex-wrap: wrap;
      gap: 6px;
      margin-top: var(--space-2);
    }
    .hint-box {
      margin-top: var(--space-3);
      padding: 10px 12px;
      border-radius: 6px;
      background: var(--surface-container-low);
      border: 1px dashed var(--outline);
      font-size: 12px;
      color: var(--ink-muted);
      line-height: 1.4;
    }
    .card {
      background: var(--surface-container);
      border: 1px solid var(--outline-variant);
      border-radius: 8px;
      padding: var(--space-6);
      transition: box-shadow 200ms ease, border-color 200ms ease;
    }
    .card:hover {
      border-color: var(--outline);
      box-shadow: 0 2px 8px rgba(0, 0, 0, 0.04);
    }
    .card-header {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      margin-bottom: var(--space-4);
    }
    .card-title {
      margin: 0;
      font-size: 15px;
      font-weight: 600;
      color: var(--primary);
      letter-spacing: -0.01em;
    }
    .card-note {
      font-family: var(--mono);
      font-size: 11px;
      color: var(--ink-muted);
      font-variant-numeric: tabular-nums;
    }

    /* M3 32px Filter Chips + Matching Search Field */
    .toolbar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      margin-bottom: var(--space-4);
    }
    .chips {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }
    .chip {
      position: relative;
      overflow: hidden;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 6px;
      height: 32px;
      padding: 0 var(--space-3);
      border-radius: 8px;
      border: 1px solid var(--outline-variant);
      background: var(--surface-container-low);
      color: var(--ink-muted);
      font-family: var(--sans);
      font-size: 12px;
      font-weight: 500;
      line-height: 1;
      white-space: nowrap;
      cursor: pointer;
      user-select: none;
      transition: background-color 150ms ease, border-color 150ms ease, color 150ms ease;
    }
    .chip::after {
      content: "";
      position: absolute;
      inset: 0;
      background: currentColor;
      opacity: 0;
      pointer-events: none;
      transition: opacity 150ms ease;
    }
    .chip:hover::after { opacity: 0.08; }
    .chip:active::after { opacity: 0.12; }
    .chip:focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: 2px;
    }
    .chip-check {
      display: none;
      width: 12px;
      height: 12px;
      flex: 0 0 auto;
    }
    .chip.active {
      background: var(--primary);
      color: var(--on-primary);
      border-color: var(--primary);
    }
    .chip.active .chip-check { display: block; }

    .search-wrap {
      position: relative;
      display: inline-flex;
      align-items: center;
    }
    .search-icon {
      position: absolute;
      left: 10px;
      width: 14px;
      height: 14px;
      color: var(--ink-muted);
      pointer-events: none;
    }
    .search-input {
      height: 32px;
      padding: 0 var(--space-3) 0 30px;
      border: 1px solid var(--outline-variant);
      border-radius: 8px;
      background: var(--surface-container-low);
      color: var(--primary);
      font-family: var(--sans);
      font-size: 12px;
      line-height: 1;
      min-width: 192px;
      transition: border-color 150ms ease, background-color 150ms ease;
    }
    .search-input:focus {
      outline: 2px solid var(--accent);
      outline-offset: 1px;
      border-color: var(--outline);
      background: var(--surface-container);
    }

    /* Data Tables: M3-inspired row clarity & tabular numbers */
    table {
      width: 100%;
      border-collapse: collapse;
    }
    thead tr { height: 40px; }
    th {
      text-align: left;
      font-family: var(--mono);
      font-size: 11px;
      font-weight: 500;
      text-transform: uppercase;
      letter-spacing: 0.05em;
      color: var(--ink-muted);
      padding: 0 var(--space-3) 0 0;
      border-bottom: 1px solid var(--outline-variant);
      vertical-align: middle;
    }
    tbody tr {
      transition: background-color 120ms ease;
    }
    tbody tr:hover {
      background: rgba(17, 18, 20, 0.025);
    }
    td {
      min-height: 52px;
      padding: 14px var(--space-3) 14px 0;
      border-bottom: 1px solid var(--outline-variant);
      vertical-align: middle;
      font-size: 13px;
      font-variant-numeric: tabular-nums;
    }
    tbody tr:last-child td { border-bottom: none; }

    .mono { font-family: var(--mono); font-size: 12px; font-variant-numeric: tabular-nums; }
    .muted { color: var(--ink-muted); font-size: 12px; font-variant-numeric: tabular-nums; }

    .pill {
      display: inline-flex;
      align-items: center;
      height: 20px;
      padding: 0 var(--space-2);
      border-radius: 9999px;
      font-family: var(--mono);
      font-size: 10px;
      font-weight: 600;
      text-transform: uppercase;
      letter-spacing: 0.05em;
      line-height: 1;
      white-space: nowrap;
      vertical-align: middle;
    }
    .pill-green { background: var(--green-bg); color: var(--green-fg); }
    .pill-blue { background: var(--blue-bg); color: var(--blue-fg); }
    .pill-yellow { background: var(--yellow-bg); color: var(--yellow-fg); }
    .pill-red { background: var(--red-bg); color: var(--red-fg); }
    .pill-neutral { background: var(--neutral-bg); color: var(--neutral-fg); }

    .timeline-list, .feed-list {
      display: flex;
      flex-direction: column;
    }
    .list-row {
      display: flex;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3) 0;
      border-bottom: 1px solid var(--outline-variant);
    }
    .list-row:last-child { border-bottom: none; }
    .empty {
      padding: var(--space-4) 0;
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

    @media (pointer: coarse) {
      .btn { height: 44px; }
      .chip { height: 36px; }
      .search-input { height: 36px; }
    }
    @media (prefers-reduced-motion: reduce) {
      .reveal { opacity: 1; transform: none; transition: none; }
      * { transition-duration: 0.01ms !important; }
    }
    @media (max-width: 960px) {
      .kpi-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
      .split-grid { grid-template-columns: 1fr; }
      .main-grid { grid-template-columns: 1fr; }
      .inventory-grid { grid-template-columns: 1fr; gap: var(--space-4); }
      .inventory-col + .inventory-col { border-left: none; border-top: 1px solid var(--outline-variant); padding-left: 0; padding-top: var(--space-4); }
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
          <span id="spec-hash">${safeSpecShort ? "spec #" + safeSpecShort : "spec -"}</span>
          <span>/</span>
          <span id="utc-clock">UTC --:--</span>
        </div>
      </div>
      <div class="controls" role="toolbar" aria-label="Dashboard controls">
        <button id="toggle-auto" class="btn btn-tonal" type="button" aria-pressed="true">
          <span class="status-dot" aria-hidden="true"></span>
          <span id="toggle-auto-label">Auto-refresh: 30s</span>
        </button>
        <button id="refresh-btn" class="btn btn-filled" type="button">
          <svg class="btn-icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M13.5 8a5.5 5.5 0 1 1-1.35-3.6" />
            <path d="M13.5 2.5v2.75H10.75" />
          </svg>
          <span>Refresh</span>
          <kbd>R</kbd>
        </button>
        <a class="btn btn-outlined" href="${actionsHref}" target="_blank" rel="noopener noreferrer">
          <span>Open GitHub Actions</span>
          <svg class="btn-icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M6.5 3.5H3.5a1 1 0 0 0-1 1v8a1 1 0 0 0 1 1h8a1 1 0 0 0 1-1v-3" />
            <path d="M9.5 2.5h4v4" />
            <path d="M7.5 8.5l6-6" />
          </svg>
        </a>
      </div>
    </header>

    <div id="error-banner" class="banner" role="status" aria-live="polite"></div>

    <section id="manifest-strip" class="manifest-strip reveal" aria-label="Manifest Inventory Strip">
      <span>Loading compiled manifest overview...</span>
    </section>

    <section class="kpi-grid reveal" aria-label="Overview Metrics">
      <div class="kpi-card">
        <div class="kpi-label">Runtimes Online</div>
        <div class="kpi-value" id="kpi-runtimes">-</div>
        <div class="kpi-sub" id="kpi-runtimes-sub">Checking runner status</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">Automations</div>
        <div class="kpi-value" id="kpi-automations">-</div>
        <div class="kpi-sub" id="kpi-automations-sub">Loading inventory</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">Active &amp; Waiting</div>
        <div class="kpi-value" id="kpi-active">-</div>
        <div class="kpi-sub" id="kpi-active-sub">Checking workflow queue</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">Scheduled Next 24h</div>
        <div class="kpi-value" id="kpi-scheduled">-</div>
        <div class="kpi-sub">UTC cron triggers</div>
      </div>
    </section>

    <section class="split-grid reveal" aria-label="Runtimes and Triggers">
      <div class="card">
        <div class="card-header">
          <h2 class="card-title">Runtimes</h2>
          <span class="card-note" id="runtimes-note"></span>
        </div>
        <div id="runtimes-list" class="feed-list">
          <div class="empty">Loading runtime inventory...</div>
        </div>
        <div id="runtimes-hint" class="hint-box" style="display:none;"></div>
      </div>

      <div class="card">
        <div class="card-header">
          <h2 class="card-title">Triggers</h2>
          <span class="card-note" id="triggers-note"></span>
        </div>
        <div id="triggers-list" class="feed-list">
          <div class="empty">Loading trigger inventory...</div>
        </div>
      </div>
    </section>

    <section class="main-grid reveal">
      <div class="card">
        <div class="card-header">
          <h2 class="card-title">Automations</h2>
          <span class="card-note" id="auto-count-note"></span>
        </div>
        <div class="toolbar">
          <div class="chips" id="filter-chips" role="group" aria-label="Filter automations by trigger or status">
            <button class="chip active" data-filter="all" type="button" aria-pressed="true"><svg class="chip-check" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 6.2 5 8.7 9.5 3.5"/></svg><span>All</span></button>
            <button class="chip" data-filter="enabled" type="button" aria-pressed="false"><svg class="chip-check" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 6.2 5 8.7 9.5 3.5"/></svg><span>Enabled</span></button>
            <button class="chip" data-filter="cron" type="button" aria-pressed="false"><svg class="chip-check" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 6.2 5 8.7 9.5 3.5"/></svg><span>Cron</span></button>
            <button class="chip" data-filter="webhook" type="button" aria-pressed="false"><svg class="chip-check" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 6.2 5 8.7 9.5 3.5"/></svg><span>Webhook</span></button>
            <button class="chip" data-filter="manual" type="button" aria-pressed="false"><svg class="chip-check" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 6.2 5 8.7 9.5 3.5"/></svg><span>Manual</span></button>
            <button class="chip" data-filter="disabled" type="button" aria-pressed="false"><svg class="chip-check" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 6.2 5 8.7 9.5 3.5"/></svg><span>Disabled</span></button>
          </div>
          <div class="search-wrap">
            <svg class="search-icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <circle cx="7" cy="7" r="4.5" />
              <path d="M10.5 10.5L13.5 13.5" />
            </svg>
            <input id="search-input" class="search-input" type="search" placeholder="Filter by ID or repo..." aria-label="Filter automations" />
          </div>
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
          <h2 class="card-title">Webhook & Cron Logs</h2>
          <span class="card-note" id="ingress-note"></span>
        </div>
        <div class="toolbar" style="margin-bottom:var(--space-2);">
          <div class="chips" id="log-filter-chips" role="group" aria-label="Filter webhook and cron logs">
            <button class="chip active" data-log-filter="all" type="button" aria-pressed="true"><svg class="chip-check" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 6.2 5 8.7 9.5 3.5"/></svg><span>All</span></button>
            <button class="chip" data-log-filter="webhooks" type="button" aria-pressed="false"><svg class="chip-check" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 6.2 5 8.7 9.5 3.5"/></svg><span>Webhooks</span></button>
            <button class="chip" data-log-filter="cron" type="button" aria-pressed="false"><svg class="chip-check" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 6.2 5 8.7 9.5 3.5"/></svg><span>Cron</span></button>
            <button class="chip" data-log-filter="rejected" type="button" aria-pressed="false"><svg class="chip-check" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 6.2 5 8.7 9.5 3.5"/></svg><span>Rejected</span></button>
          </div>
        </div>
        <div id="ingress-list" class="feed-list">
          <div class="empty">Loading webhook & cron logs...</div>
        </div>
      </div>
    </section>

    <section class="split-grid reveal" aria-label="Work-Item Guards and Run Receipts">
      <div class="card">
        <div class="card-header">
          <h2 class="card-title">Work-Item Guards</h2>
          <span class="card-note" id="guards-note">0 tracked</span>
        </div>
        <div id="guards-list" class="feed-list">
          <div class="empty">No active work-item guard records yet.</div>
        </div>
      </div>

      <div class="card">
        <div class="card-header">
          <h2 class="card-title">Recent Run Receipts</h2>
          <span class="card-note" id="receipts-note">0 recorded</span>
        </div>
        <div id="receipts-list" class="feed-list">
          <div class="empty">No signed receipt callbacks recorded yet.</div>
        </div>
      </div>
    </section>

    <section class="card reveal" aria-label="Zero-Knowledge Manifest Inventory">
      <div class="card-header">
        <h2 class="card-title">Manifest Inventory</h2>
        <span class="card-note">Zero-knowledge Cloudflare snapshot</span>
      </div>
      <div class="inventory-grid">
        <div class="inventory-col">
          <div class="inventory-heading" id="projects-heading">Projects</div>
          <div id="projects-list" class="feed-list">
            <div class="empty">Loading projects...</div>
          </div>
        </div>
        <div class="inventory-col">
          <div class="inventory-heading" id="secrets-heading">Secrets (Zero-Knowledge)</div>
          <div id="secrets-summary"></div>
        </div>
        <div class="inventory-col">
          <div class="inventory-heading" id="skills-heading">Global Skills</div>
          <div id="skills-list"></div>
        </div>
      </div>
    </section>
  </div>

  <script>
    (() => {
      let currentData = null;
      let activeFilter = "all";
      let activeLogFilter = "all";
      let searchTerm = "";
      let autoRefresh = true;
      let timerId = null;

      function el(tag, className, text) {
        const node = document.createElement(tag);
        if (className) node.className = className;
        if (text !== undefined && text !== null) node.textContent = String(text);
        return node;
      }

      function warningIcon() {
        const svgNS = "http://www.w3.org/2000/svg";
        const svg = document.createElementNS(svgNS, "svg");
        svg.setAttribute("viewBox", "0 0 16 16");
        svg.setAttribute("width", "16");
        svg.setAttribute("height", "16");
        svg.setAttribute("fill", "none");
        svg.setAttribute("stroke", "currentColor");
        svg.setAttribute("stroke-width", "1.5");
        svg.setAttribute("stroke-linecap", "round");
        svg.setAttribute("stroke-linejoin", "round");
        svg.setAttribute("aria-hidden", "true");
        const tri = document.createElementNS(svgNS, "path");
        tri.setAttribute("d", "M8 2.2 14.2 13.2H1.8L8 2.2Z");
        const line = document.createElementNS(svgNS, "path");
        line.setAttribute("d", "M8 6.4v3");
        const dot = document.createElementNS(svgNS, "path");
        dot.setAttribute("d", "M8 11.4h.01");
        svg.append(tri, line, dot);
        return svg;
      }

      function formatGitHubError(raw) {
        const str = String(raw || "");
        const statusMatch = str.match(/\\((\\d{3})\\)/);
        const code = statusMatch ? statusMatch[1] : "";
        let message = str;
        const braceIdx = str.indexOf("{");
        if (braceIdx >= 0) {
          try {
            const parsed = JSON.parse(str.slice(braceIdx));
            if (parsed && typeof parsed.message === "string") {
              message = parsed.message;
            }
          } catch {
            // Keep raw message if JSON snippet is malformed.
          }
        }
        if (code === "401") {
          return "GitHub Actions unavailable (HTTP 401: " + message + ") — configure GITHUB_DISPATCH_TOKEN to load workflow runs.";
        }
        return "GitHub Actions warning" + (code ? " (HTTP " + code + ")" : "") + ": " + message;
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
        if (t.type === "cron") {
          return t.name ? "cron:" + t.name + " (" + (t.cron || "") + ")" : "cron: " + (t.cron || "");
        }
        if (t.type === "webhook") {
          const src = t.name || t.source || "webhook";
          const evt = t.event ? ":" + t.event : "";
          const lbl = t.label ? " (" + t.label + ")" : "";
          return "webhook:" + src + evt + lbl;
        }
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
          titleLine.style.display = "flex";
          titleLine.style.alignItems = "center";
          titleLine.style.gap = "8px";
          titleLine.appendChild(el("strong", "", a.id));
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

      function matchesLogFilter(ev) {
        if (activeLogFilter === "all") return true;
        if (activeLogFilter === "cron") return ev.kind === "cron_dispatched" || ev.kind === "cron_blocked_guard";
        if (activeLogFilter === "webhooks") return ev.kind !== "cron_dispatched" && ev.kind !== "cron_blocked_guard";
        if (activeLogFilter === "rejected") {
          return ev.kind === "webhook_rejected" || ev.kind === "webhook_rate_limited" || ev.kind === "webhook_ignored" || ev.kind === "webhook_duplicate" || ev.kind === "webhook_blocked_guard" || ev.kind === "cron_blocked_guard";
        }
        return true;
      }

      function formatLogTimestamp(ts) {
        const d = new Date(ts);
        if (Number.isNaN(d.getTime())) return "-";
        return d.toISOString().slice(11, 19) + " UTC";
      }

      function renderIngress(data) {
        const list = document.getElementById("ingress-list");
        list.textContent = "";
        const ing = data.ingress || {
          totalDispatched: 0,
          totalDuplicates: 0,
          totalRateLimited: 0,
          totalRejected: 0,
          totalIgnored: 0,
          totalCronDispatched: 0,
          recentEvents: [],
        };
        document.getElementById("ingress-note").textContent =
          ing.totalDispatched + " webhook · " + ing.totalCronDispatched + " cron · " +
          (ing.totalRejected + ing.totalRateLimited) + " blocked";

        const events = (ing.recentEvents || []).filter(matchesLogFilter);
        if (events.length === 0) {
          list.appendChild(el("div", "empty", "No matching webhook or cron log entries."));
          return;
        }
        for (const ev of events.slice(0, 25)) {
          const row = el("div", "list-row");
          const left = document.createElement("div");
          const topLine = document.createElement("div");
          topLine.style.display = "flex";
          topLine.style.alignItems = "center";
          topLine.style.gap = "6px";
          topLine.style.flexWrap = "wrap";
          const srcLabel = ev.source || (ev.kind === "cron_dispatched" ? "cron" : "webhook");
          topLine.appendChild(el("span", "pill pill-neutral", srcLabel));
          const title = ev.automationId && ev.automationId !== "-"
            ? ev.automationId + (ev.repo && ev.repo !== "-" ? " · " + ev.repo : "")
            : (ev.repo && ev.repo !== "-" ? ev.repo : srcLabel);
          topLine.appendChild(el("span", "mono", title));
          left.appendChild(topLine);
          const metaText = ev.detail + (ev.deliveryId ? " · id:" + ev.deliveryId.slice(0, 14) : "");
          left.appendChild(el("div", "muted", metaText));

          const right = document.createElement("div");
          right.style.textAlign = "right";
          let cls = "pill pill-neutral";
          if (ev.kind === "webhook_dispatched" || ev.kind === "cron_dispatched" || ev.kind === "receipt_recorded" || ev.kind === "circuit_reset") cls = "pill pill-green";
          else if (ev.kind === "webhook_rate_limited" || ev.kind === "webhook_rejected" || ev.kind === "webhook_blocked_guard" || ev.kind === "cron_blocked_guard") cls = "pill pill-red";
          else if (ev.kind === "webhook_duplicate" || ev.kind === "webhook_ignored") cls = "pill pill-yellow";
          const pillLabel = ev.kind === "cron_dispatched" ? "cron" : ev.kind.replace("webhook_", "").replace(/_/g, " ");
          right.appendChild(el("span", cls, pillLabel));
          right.appendChild(el("div", "muted mono", formatLogTimestamp(ev.ts)));
          row.append(left, right);
          list.appendChild(row);
        }
      }

      function showBanner(text) {
        const banner = document.getElementById("error-banner");
        banner.textContent = "";
        if (text) {
          banner.appendChild(warningIcon());
          banner.appendChild(el("span", "", text));
          banner.classList.add("visible");
        } else {
          banner.classList.remove("visible");
        }
      }

      function renderManifestStrip(data) {
        const strip = document.getElementById("manifest-strip");
        strip.textContent = "";
        const c = data.counts || {};
        const inv = data.inventory || { secretProvidersCount: 0, secretProviderTypes: [], projectSecretsCount: 0, globalSkills: [], allowedActorsCount: 0 };
        const typesText = inv.secretProviderTypes && inv.secretProviderTypes.length > 0 ? inv.secretProviderTypes.join(", ") : "none";
        const parts = [
          { num: String(c.projectsTotal ?? 0), label: " Projects" },
          { num: String(c.runtimesTotal ?? 0), label: " Runtimes" },
          { num: String(c.triggersTotal ?? 0), label: " Triggers (" + (c.webhooksTotal ?? 0) + "w · " + (c.cronsTotal ?? 0) + "c)" },
          { num: String(inv.secretProvidersCount ?? 0), label: " Secret Providers (" + typesText + " · " + (inv.projectSecretsCount ?? 0) + " refs)" },
          { num: String((inv.globalSkills || []).length), label: " Skills" },
          { num: String(c.allowedActorsTotal ?? inv.allowedActorsCount ?? 0), label: " Actors" },
        ];
        if ((inv.artifactStoresCount ?? 0) > 0) {
          const storeTypes = inv.artifactStoreTypes && inv.artifactStoreTypes.length > 0 ? inv.artifactStoreTypes.join(", ") : "configured";
          parts.splice(4, 0, {
            num: String(inv.artifactStoresCount),
            label: " Artifact Stores (" + storeTypes + ")",
          });
        }
        parts.forEach((p, idx) => {
          if (idx > 0) {
            strip.appendChild(el("span", "manifest-strip-dot", "·"));
          }
          const item = el("span", "manifest-strip-item");
          item.appendChild(el("strong", "", p.num));
          item.appendChild(document.createTextNode(p.label));
          strip.appendChild(item);
        });
      }

      function runtimePill(status) {
        if (status === "online") return el("span", "pill pill-green", "online");
        if (status === "busy") return el("span", "pill pill-blue", "busy");
        if (status === "offline") return el("span", "pill pill-red", "offline");
        return el("span", "pill pill-neutral", "unknown");
      }

      function renderRuntimes(data) {
        const list = document.getElementById("runtimes-list");
        const hintEl = document.getElementById("runtimes-hint");
        list.textContent = "";
        const items = data.runtimes || [];
        const c = data.counts || {};
        if (data.runnerStatusSource === "github") {
          document.getElementById("runtimes-note").textContent =
            ((c.runtimesOnline ?? 0) + (c.runtimesBusy ?? 0)) + "/" + items.length + " live";
        } else {
          document.getElementById("runtimes-note").textContent = items.length + " configured";
        }

        if (data.runnerStatusHint) {
          hintEl.textContent = data.runnerStatusHint;
          hintEl.style.display = "block";
        } else {
          hintEl.style.display = "none";
        }

        if (items.length === 0) {
          list.appendChild(el("div", "empty", "No runtimes compiled into manifest.json."));
          return;
        }

        for (const rt of items) {
          const row = el("div", "list-row");
          const left = document.createElement("div");
          const head = document.createElement("div");
          head.style.display = "flex";
          head.style.alignItems = "center";
          head.style.gap = "8px";
          head.appendChild(el("strong", "", rt.name));
          head.appendChild(el("span", "pill pill-neutral", rt.location));
          left.appendChild(head);

          const harnessText = (rt.harnesses || []).map((h) => h.name + " (" + h.authMode + ")").join(", ");
          left.appendChild(el("div", "muted mono", rt.os + "/" + rt.arch + " · " + rt.isolation + " · " + rt.slots + " slots"));
          left.appendChild(el("div", "muted", (harnessText ? harnessText + " · " : "") + "projects: " + (rt.projects || []).join(", ")));

          const right = document.createElement("div");
          right.style.textAlign = "right";
          right.appendChild(runtimePill(rt.status));
          let sub = "status unavailable";
          if (data.runnerStatusSource === "github") {
            if (rt.runnersTotal === 0) {
              sub = "0 runners registered";
            } else if (rt.status === "busy") {
              sub = rt.runnersBusy + "/" + rt.runnersOnline + " busy";
            } else {
              sub = rt.runnersOnline + "/" + rt.runnersTotal + " online";
            }
          }
          right.appendChild(el("div", "muted mono", sub));
          row.append(left, right);
          list.appendChild(row);
        }
      }

      function renderTriggers(data) {
        const list = document.getElementById("triggers-list");
        list.textContent = "";
        const items = data.triggers || [];
        const enabledCount = items.filter((t) => t.enabled).length;
        document.getElementById("triggers-note").textContent = enabledCount + "/" + items.length + " enabled";

        if (items.length === 0) {
          list.appendChild(el("div", "empty", "No triggers declared in manifest.json."));
          return;
        }

        for (const t of items) {
          const row = el("div", "list-row");
          const left = document.createElement("div");
          const head = document.createElement("div");
          head.style.display = "flex";
          head.style.alignItems = "center";
          head.style.gap = "8px";
          head.appendChild(el("strong", "", t.id));
          head.appendChild(el("span", "pill pill-neutral", t.type));
          left.appendChild(head);

          if (t.type === "webhook") {
            left.appendChild(el("div", "muted mono", "POST " + (t.routePath || "/webhooks/" + t.id) + (t.provider ? " · " + t.provider : "")));
          } else {
            left.appendChild(el("div", "muted mono", (t.cron || "") + " UTC"));
          }
          const usage = (t.usedByAutomations || 0) + (t.usedByAutomations === 1 ? " automation" : " automations");
          left.appendChild(el("div", "muted", usage + (t.rateLimitPerHour ? " · " + t.rateLimitPerHour + "/hr cap" : "")));

          const right = document.createElement("div");
          right.style.textAlign = "right";
          if (!t.enabled) {
            right.appendChild(el("span", "pill pill-neutral", "disabled"));
          } else if (t.type === "webhook") {
            if (t.secretBound === true) {
              right.appendChild(el("span", "pill pill-green", "secret bound"));
            } else if (t.secretBound === false) {
              right.appendChild(el("span", "pill pill-red", "missing secret"));
            } else {
              right.appendChild(el("span", "pill pill-green", "enabled"));
            }
          } else {
            right.appendChild(el("span", "pill pill-green", "active"));
          }

          if (t.type === "webhook" && t.secretBinding) {
            right.appendChild(el("div", "muted mono", t.authType || "hmac-sha256"));
          } else if (t.nextScheduledAt) {
            right.appendChild(el("div", "muted mono", "next " + countdown(t.nextScheduledAt)));
          }
          row.append(left, right);
          list.appendChild(row);
        }
      }

      async function resetWorkItem(itemKey) {
        try {
          const resp = await fetch("/api/work-items/reset", {
            method: "POST",
            headers: { "Content-Type": "application/json", Accept: "application/json" },
            body: JSON.stringify({ itemKey }),
          });
          if (!resp.ok) throw new Error("Reset HTTP " + resp.status);
          await loadOverview();
        } catch (err) {
          showBanner("Failed to reset work item: " + (err && err.message ? err.message : String(err)));
        }
      }

      function renderOperational(data) {
        const op = data.operational || { workItems: [], recentReceipts: [], openCircuits: 0 };
        const guardsList = document.getElementById("guards-list");
        const receiptsList = document.getElementById("receipts-list");
        guardsList.textContent = "";
        receiptsList.textContent = "";

        const workItems = op.workItems || [];
        const openCount = op.openCircuits || 0;
        document.getElementById("guards-note").textContent =
          workItems.length + " tracked" + (openCount > 0 ? " · " + openCount + " circuit open" : "");

        if (workItems.length === 0) {
          guardsList.appendChild(el("div", "empty", "No active work-item guard records yet."));
        } else {
          for (const wi of workItems.slice(0, 20)) {
            const row = el("div", "list-row");
            const left = document.createElement("div");
            left.appendChild(el("div", "mono", wi.itemKey));
            const sub = wi.attempts + " attempt(s) · " + wi.consecutiveFailures + " consecutive fail(s)" +
              (wi.prNumber ? " · PR #" + wi.prNumber : "") +
              (wi.lastOutcome ? " · last: " + wi.lastOutcome : "");
            left.appendChild(el("div", "muted", sub));

            const right = document.createElement("div");
            right.style.display = "flex";
            right.style.alignItems = "center";
            right.style.gap = "8px";
            const nowMs = Date.now();
            if (wi.circuitOpen) {
              right.appendChild(el("span", "pill pill-red", "circuit open"));
            } else if (wi.cooldownUntil > nowMs) {
              right.appendChild(el("span", "pill pill-yellow", "cooldown"));
            } else {
              right.appendChild(el("span", "pill pill-green", "ok"));
            }
            if (wi.circuitOpen || wi.consecutiveFailures > 0 || wi.cooldownUntil > nowMs) {
              const btn = el("button", "btn btn-outlined", "Reset");
              btn.type = "button";
              btn.style.height = "28px";
              btn.style.padding = "0 10px";
              btn.style.fontSize = "12px";
              btn.addEventListener("click", () => { void resetWorkItem(wi.itemKey); });
              right.appendChild(btn);
            }
            row.append(left, right);
            guardsList.appendChild(row);
          }
        }

        const receipts = op.recentReceipts || [];
        document.getElementById("receipts-note").textContent = receipts.length + " recorded";
        if (receipts.length === 0) {
          receiptsList.appendChild(el("div", "empty", "No signed receipt callbacks recorded yet."));
        } else {
          for (const rec of receipts.slice(0, 20)) {
            const row = el("div", "list-row");
            const left = document.createElement("div");
            left.appendChild(el("div", "mono", rec.automationId + " · " + rec.repo + (rec.prNumber ? " (PR #" + rec.prNumber + ")" : "")));
            const shaPart = rec.receiptSha256 ? " · sha:" + rec.receiptSha256.slice(0, 10) : "";
            const revPart = rec.reviewVerdict ? " · review:" + rec.reviewVerdict : "";
            left.appendChild(el("div", "muted", rec.harness + " · checks " + rec.checksPassed + "p/" + rec.checksFailed + "f" + revPart + shaPart));

            const right = document.createElement("div");
            right.style.textAlign = "right";
            const cls = rec.outcome === "success" ? "pill pill-green" : "pill pill-red";
            right.appendChild(el("span", cls, rec.outcome.replace(/_/g, " ")));
            right.appendChild(el("div", "muted mono", relTime(rec.ts)));
            row.append(left, right);
            receiptsList.appendChild(row);
          }
        }
      }

      function renderInventory(data) {
        const projects = data.projects || [];
        const inv = data.inventory || { secretProvidersCount: 0, secretProviderTypes: [], projectSecretsCount: 0, globalSkills: [], allowedActorsCount: 0 };

        document.getElementById("projects-heading").textContent = "Projects (" + projects.length + ")";
        const pList = document.getElementById("projects-list");
        pList.textContent = "";
        if (projects.length === 0) {
          pList.appendChild(el("div", "empty", "No projects compiled."));
        } else {
          for (const p of projects) {
            const row = el("div", "list-row");
            row.style.padding = "8px 0";
            const left = document.createElement("div");
            left.appendChild(el("strong", "", p.id));
            left.appendChild(el("div", "muted mono", p.repo));
            const right = document.createElement("div");
            right.style.textAlign = "right";
            right.appendChild(el("div", "mono", p.defaultRuntime));
            right.appendChild(el("div", "muted", p.secretCount + (p.secretCount === 1 ? " secret ref" : " secret refs")));
            row.append(left, right);
            pList.appendChild(row);
          }
        }

        const sContainer = document.getElementById("secrets-summary");
        sContainer.textContent = "";
        sContainer.appendChild(
          el("div", "mono", inv.secretProvidersCount + " providers · " + inv.projectSecretsCount + " project refs"),
        );
        const typeRow = el("div", "pill-row");
        if (inv.secretProviderTypes && inv.secretProviderTypes.length > 0) {
          for (const t of inv.secretProviderTypes) {
            typeRow.appendChild(el("span", "pill pill-neutral", t));
          }
        } else {
          typeRow.appendChild(el("span", "muted", "No secret providers declared"));
        }
        sContainer.appendChild(typeRow);
        const zkNote = el("div", "muted", "Zero vault names, URIs, or values stored on Cloudflare.");
        zkNote.style.marginTop = "10px";
        sContainer.appendChild(zkNote);
        if ((inv.artifactStoresCount ?? 0) > 0) {
          const artMeta = el("div", "mono", inv.artifactStoresCount + " artifact store" + (inv.artifactStoresCount === 1 ? "" : "s"));
          artMeta.style.marginTop = "12px";
          sContainer.appendChild(artMeta);
          const artRow = el("div", "pill-row");
          for (const t of inv.artifactStoreTypes || []) {
            artRow.appendChild(el("span", "pill pill-neutral", t));
          }
          sContainer.appendChild(artRow);
        }

        const skills = inv.globalSkills || [];
        document.getElementById("skills-heading").textContent = "Global Skills (" + skills.length + ")";
        const kContainer = document.getElementById("skills-list");
        kContainer.textContent = "";
        if (skills.length === 0) {
          kContainer.appendChild(el("div", "empty", "No global skills configured."));
        } else {
          const skillRow = el("div", "pill-row");
          for (const slug of skills) {
            skillRow.appendChild(el("span", "pill pill-neutral", slug));
          }
          kContainer.appendChild(skillRow);
          const ovNote = el("div", "muted", "Staged read-only (0444); repo-local skills override matching slugs.");
          ovNote.style.marginTop = "10px";
          kContainer.appendChild(ovNote);
        }
      }

      function renderAll(data) {
        currentData = data;
        document.getElementById("utc-clock").textContent = "UTC " + (data.generatedAt || "").slice(11, 16);
        if (data.specSha256) {
          document.getElementById("spec-hash").textContent = "spec #" + data.specSha256.slice(0, 8);
        }
        showBanner(data.githubError ? formatGitHubError(data.githubError) : "");

        const c = data.counts;
        if (data.runnerStatusSource === "github") {
          const ready = (c.runtimesOnline ?? 0) + (c.runtimesBusy ?? 0);
          document.getElementById("kpi-runtimes").textContent = String(ready) + "/" + String(c.runtimesTotal ?? 0);
          const offlinePart = c.runtimesOffline > 0 ? " · " + c.runtimesOffline + " offline" : "";
          document.getElementById("kpi-runtimes-sub").textContent = (c.runtimesOnline ?? 0) + " idle · " + (c.runtimesBusy ?? 0) + " busy" + offlinePart;
        } else {
          document.getElementById("kpi-runtimes").textContent = String(c.runtimesTotal ?? 0);
          document.getElementById("kpi-runtimes-sub").textContent =
            data.runnerStatusSource === "permission_required" ? "Grant Administration: Read-only" : "Runner status unavailable";
        }

        document.getElementById("kpi-automations").textContent = String(c.automationsEnabled) + "/" + String(c.automationsTotal);
        document.getElementById("kpi-automations-sub").textContent =
          String(c.automationsEnabled) + " enabled · " + String(c.projectsTotal ?? 0) + " projects";
        document.getElementById("kpi-active").textContent = String(c.activeRuns + c.waitingApprovalRuns);
        document.getElementById("kpi-active-sub").textContent = c.waitingApprovalRuns + " waiting approval · " + c.activeRuns + " running";
        document.getElementById("kpi-scheduled").textContent = String(c.scheduledNext24h);

        renderManifestStrip(data);
        renderRuntimes(data);
        renderTriggers(data);
        renderAutomations(data);
        renderSchedule(data);
        renderRuns(data);
        renderIngress(data);
        renderOperational(data);
        renderInventory(data);
      }

      async function loadOverview() {
        try {
          const resp = await fetch("/api/overview", { headers: { Accept: "application/json" } });
          if (!resp.ok) throw new Error("Overview HTTP " + resp.status);
          const data = await resp.json();
          renderAll(data);
        } catch (err) {
          showBanner("Failed to refresh overview: " + (err && err.message ? err.message : String(err)));
        }
      }

      document.getElementById("filter-chips").addEventListener("click", (e) => {
        const btn = e.target.closest("[data-filter]");
        if (!btn) return;
        activeFilter = btn.getAttribute("data-filter") || "all";
        for (const elBtn of document.querySelectorAll("#filter-chips .chip")) {
          const isMatch = elBtn === btn;
          elBtn.classList.toggle("active", isMatch);
          elBtn.setAttribute("aria-pressed", String(isMatch));
        }
        if (currentData) renderAutomations(currentData);
      });

      document.getElementById("log-filter-chips").addEventListener("click", (e) => {
        const btn = e.target.closest("[data-log-filter]");
        if (!btn) return;
        activeLogFilter = btn.getAttribute("data-log-filter") || "all";
        for (const elBtn of document.querySelectorAll("#log-filter-chips .chip")) {
          const isMatch = elBtn === btn;
          elBtn.classList.toggle("active", isMatch);
          elBtn.setAttribute("aria-pressed", String(isMatch));
        }
        if (currentData) renderIngress(currentData);
      });

      document.getElementById("search-input").addEventListener("input", (e) => {
        searchTerm = (e.target.value || "").trim().toLowerCase();
        if (currentData) renderAutomations(currentData);
      });

      document.getElementById("refresh-btn").addEventListener("click", () => { void loadOverview(); });

      const toggleBtn = document.getElementById("toggle-auto");
      const toggleLabel = document.getElementById("toggle-auto-label");
      toggleBtn.addEventListener("click", () => {
        autoRefresh = !autoRefresh;
        toggleBtn.setAttribute("aria-pressed", String(autoRefresh));
        toggleBtn.className = autoRefresh ? "btn btn-tonal" : "btn btn-outlined";
        toggleLabel.textContent = autoRefresh ? "Auto-refresh: 30s" : "Auto-refresh: Off";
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
