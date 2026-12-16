package dashboard

const dashboardHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>Open Software Factory — Local Dashboard</title>
  <style>
    :root {
      --bg: #FAF9F5;
      --card: #FFFFFF;
      --ink: #16181C;
      --muted: #646873;
      --border: #E2E0D8;
      --accent: #E86A2C;
      --ok-bg: #ECFDF3;
      --ok-fg: #146C43;
      --warn-bg: #FFF7ED;
      --warn-fg: #B45309;
      --fail-bg: #FEF2F2;
      --fail-fg: #B91C1C;
      --mono: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
      --sans: -apple-system, BlinkMacSystemFont, "Segoe UI", Inter, sans-serif;
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      background: var(--bg);
      color: var(--ink);
      font-family: var(--sans);
      line-height: 1.5;
    }
    .wrap { max-width: 1200px; margin: 0 auto; padding: 28px 24px 48px; }
    header {
      display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between;
      gap: 16px; padding-bottom: 20px; border-bottom: 1px solid var(--border);
    }
    .brand { display: flex; align-items: center; gap: 12px; }
    .brand h1 { margin: 0; font-size: 20px; font-weight: 600; letter-spacing: -0.02em; }
    .meta { font-family: var(--mono); font-size: 12px; color: var(--muted); margin-top: 2px; }
    .controls { display: flex; align-items: center; gap: 8px; }
    button {
      height: 36px; padding: 0 14px; border-radius: 6px; border: 1px solid var(--border);
      background: var(--card); color: var(--ink); font-size: 13px; font-weight: 500;
      cursor: pointer; display: inline-flex; align-items: center; gap: 8px;
    }
    button.primary { background: var(--ink); color: #fff; border-color: var(--ink); }
    button kbd {
      font-family: var(--mono); font-size: 11px; padding: 1px 5px; border-radius: 4px;
      border: 1px solid rgba(255,255,255,0.28);
    }
    .inventory {
      margin-top: 14px; font-family: var(--mono); font-size: 12.5px; color: var(--muted);
      display: flex; flex-wrap: wrap; gap: 10px;
    }
    .inventory strong { color: var(--ink); }
    .kpis {
      margin-top: 18px; display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px;
    }
    .kpi {
      background: var(--card); border: 1px solid var(--border); border-radius: 8px;
      padding: 14px 16px;
    }
    .kpi-label { font-family: var(--mono); font-size: 11px; color: var(--muted); letter-spacing: 0.08em; }
    .kpi-val { display: block; font-size: 26px; font-weight: 600; margin-top: 4px; }
    .kpi-sub { font-size: 12px; color: var(--muted); }
    .grid {
      margin-top: 18px; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px;
    }
    .card {
      background: var(--card); border: 1px solid var(--border); border-radius: 8px; padding: 16px 18px;
    }
    .card.full { grid-column: 1 / -1; }
    .card-head {
      display: flex; align-items: center; justify-content: space-between;
      margin-bottom: 12px; padding-bottom: 10px; border-bottom: 1px solid var(--border);
    }
    .card-head h2 { margin: 0; font-size: 14px; font-weight: 600; }
    .card-head span { font-family: var(--mono); font-size: 11.5px; color: var(--muted); }
    table { width: 100%; border-collapse: collapse; font-size: 13px; }
    th {
      text-align: left; font-family: var(--mono); font-size: 11px; font-weight: 500;
      color: var(--muted); padding: 8px 6px; border-bottom: 1px solid var(--border);
    }
    td { padding: 9px 6px; border-bottom: 1px solid #F1EFE8; vertical-align: top; }
    tr:last-child td { border-bottom: 0; }
    code { font-family: var(--mono); font-size: 12px; }
    .pill {
      display: inline-block; padding: 2px 8px; border-radius: 999px; font-family: var(--mono);
      font-size: 11px; font-weight: 600;
    }
    .pill-pass { background: var(--ok-bg); color: var(--ok-fg); }
    .pill-warn { background: var(--warn-bg); color: var(--warn-fg); }
    .pill-fail { background: var(--fail-bg); color: var(--fail-fg); }
    .pill-neutral { background: #F1EFE8; color: var(--ink); }
    .error-banner {
      margin-top: 16px; padding: 12px 14px; border-radius: 6px;
      background: var(--fail-bg); color: var(--fail-fg); font-family: var(--mono); font-size: 12.5px;
    }
    @media (max-width: 900px) {
      .kpis { grid-template-columns: repeat(2, minmax(0, 1fr)); }
      .grid { grid-template-columns: 1fr; }
    }
  </style>
</head>
<body>
  <div class="wrap">
    <header>
      <div class="brand">
        <svg viewBox="0 0 64 64" width="28" height="28" aria-hidden="true">
          <rect x="2" y="2" width="60" height="60" rx="10" fill="#16181C" />
          <path d="M 40 16 H 16 V 48 H 48 V 25" fill="none" stroke="#FAF9F5" stroke-width="4.5" stroke-linecap="square" />
          <path d="M 32 48 V 32 L 40 24" fill="none" stroke="#FAF9F5" stroke-width="4.5" stroke-linecap="square" />
          <rect x="42" y="14" width="8" height="8" fill="#E86A2C" />
        </svg>
        <div>
          <h1 id="factory-title">Open Software Factory</h1>
          <div class="meta" id="factory-meta">Loading local snapshot...</div>
        </div>
      </div>
      <div class="controls">
        <button type="button" id="toggle-auto">Auto-refresh: 30s</button>
        <button type="button" class="primary" id="refresh-btn">Refresh <kbd>R</kbd></button>
      </div>
    </header>

    <div class="inventory" id="inventory-bar"></div>
    <div id="error-area"></div>

    <section class="kpis">
      <div class="kpi"><span class="kpi-label">AUTOMATIONS</span><strong class="kpi-val" id="kpi-auto">-</strong><span class="kpi-sub" id="kpi-auto-sub">-</span></div>
      <div class="kpi"><span class="kpi-label">RUNTIMES</span><strong class="kpi-val" id="kpi-rt">-</strong><span class="kpi-sub">declared hosts</span></div>
      <div class="kpi"><span class="kpi-label">SCHEDULED (24H)</span><strong class="kpi-val" id="kpi-sched">-</strong><span class="kpi-sub">UTC cron runs</span></div>
      <div class="kpi"><span class="kpi-label">DOCTOR HEALTH</span><strong class="kpi-val" id="kpi-doc">-</strong><span class="kpi-sub" id="kpi-doc-sub">-</span></div>
    </section>

    <section class="grid">
      <div class="card full">
        <div class="card-head"><h2>Automations</h2><span id="auto-count"></span></div>
        <table>
          <thead><tr><th>ID</th><th>Project</th><th>Runtime / Harness</th><th>Gates &amp; Checks</th><th>Triggers</th><th>Last Run</th></tr></thead>
          <tbody id="auto-body"></tbody>
        </table>
      </div>

      <div class="card">
        <div class="card-head"><h2>Runtimes &amp; Projects</h2><span>zero-secret manifest</span></div>
        <table>
          <thead><tr><th>Runtime</th><th>Host</th><th>Harnesses</th><th>Projects</th></tr></thead>
          <tbody id="rt-body"></tbody>
        </table>
      </div>

      <div class="card">
        <div class="card-head"><h2>Upcoming UTC Cron Schedule</h2><span id="sched-window">next 24h</span></div>
        <table>
          <thead><tr><th>Time (UTC)</th><th>Automation</th><th>Cron</th><th>Runtime</th></tr></thead>
          <tbody id="sched-body"></tbody>
        </table>
      </div>

      <div class="card full">
        <div class="card-head"><h2>Preflight Doctor Findings</h2><span id="doc-summary"></span></div>
        <table>
          <thead><tr><th>Status</th><th>Check</th><th>Location</th><th>Message</th></tr></thead>
          <tbody id="doc-body"></tbody>
        </table>
      </div>
    </section>
  </div>
  <script>
    const esc = (s) => String(s ?? "").replace(/&/g,"&amp;").replace(/</g,"&lt;").replace(/>/g,"&gt;");
    let autoRefresh = true;

    async function loadSnapshot() {
      const errArea = document.getElementById("error-area");
      try {
        const res = await fetch("/api/snapshot", { cache: "no-store" });
        const data = await res.json();
        if (!res.ok) throw new Error(data.error || "Failed to load snapshot");
        errArea.innerHTML = "";
        render(data);
      } catch (err) {
        errArea.innerHTML = '<div class="error-banner">' + esc(err.message) + '</div>';
      }
    }

    function render(data) {
      const m = data.manifest || {};
      const st = data.status || {};
      const doc = data.doctor || { summary: {}, findings: [] };
      const verMap = {};
      (data.verifications || []).forEach((v) => { verMap[v.id] = v; });

      document.getElementById("factory-title").textContent = m.factoryName || "Open Software Factory";
      document.getElementById("factory-meta").textContent =
        (m.schemaVersion || "osfs/0.1") + " / local read-only / spec " +
        (m.specSha256 ? m.specSha256.slice(0, 12) : "-") + " / " +
        new Date(data.generatedAt).toISOString().slice(11, 19) + " UTC";

      const inv = m.inventory || {};
      document.getElementById("inventory-bar").innerHTML =
        "<span><strong>" + (m.projects || []).length + "</strong> Projects</span><span>·</span>" +
        "<span><strong>" + (m.runtimes || []).length + "</strong> Runtimes</span><span>·</span>" +
        "<span><strong>" + (m.triggers || []).length + "</strong> Triggers</span><span>·</span>" +
        "<span><strong>" + (inv.secretProvidersCount || 0) + "</strong> Providers</span><span>·</span>" +
        "<span><strong>0</strong> Secrets Exposed</span>";

      const autos = st.automations || [];
      const enabledCount = autos.filter((a) => a.enabled).length;
      document.getElementById("kpi-auto").textContent = enabledCount + "/" + autos.length;
      document.getElementById("kpi-auto-sub").textContent = (m.projects || []).length + " projects";
      document.getElementById("kpi-rt").textContent = (m.runtimes || []).length;
      document.getElementById("kpi-sched").textContent = (st.scheduledRuns || []).length;
      document.getElementById("kpi-doc").textContent = doc.summary.ok ? "OK" : doc.summary.fail + " FAIL";
      document.getElementById("kpi-doc-sub").textContent = (doc.summary.pass || 0) + " pass · " + (doc.summary.warn || 0) + " warn";

      document.getElementById("auto-count").textContent = autos.length + " total";
      document.getElementById("auto-body").innerHTML = autos.map((a) => {
        const v = verMap[a.id] || {};
        const gates = [];
        if (a.approvalEnvironment) gates.push("env:" + a.approvalEnvironment);
        if (v.checksCount) gates.push(v.checksCount + " check(s)");
        if (v.reviewHarness) gates.push("review:" + v.reviewHarness);
        const trigs = (a.triggers || []).map((t) => t.name || t.type).join(", ");
        const last = a.lastRun ? (a.lastRun.conclusion || a.lastRun.status) : "-";
        return "<tr><td><code>" + esc(a.id) + "</code></td><td><code>" + esc(a.repo) +
          "</code></td><td><code>" + esc(a.runtime + "/" + a.harness) + "</code></td><td>" +
          (gates.length ? "<code>" + esc(gates.join(" · ")) + "</code>" : "-") +
          "</td><td><code>" + esc(trigs) + "</code></td><td>" + esc(last) + "</td></tr>";
      }).join("") || '<tr><td colspan="6">No automations</td></tr>';

      document.getElementById("rt-body").innerHTML = (m.runtimes || []).map((r) => {
        const hs = (r.harnesses || []).map((h) => h.name).join(", ");
        return "<tr><td><code>" + esc(r.name) + "</code></td><td><code>" + esc(r.location + " · " + r.os + "/" + r.arch) +
          "</code></td><td><code>" + esc(hs) + "</code></td><td><code>" + esc((r.projects || []).join(", ")) + "</code></td></tr>";
      }).join("") || '<tr><td colspan="4">No runtimes</td></tr>';

      const sched = (st.scheduledRuns || []).slice(0, 10);
      document.getElementById("sched-body").innerHTML = sched.map((s) =>
        "<tr><td><code>" + esc(String(s.scheduledAt).replace("T"," ").slice(0, 16)) +
        "</code></td><td><code>" + esc(s.automationId) + "</code></td><td><code>" +
        esc(s.cron) + "</code></td><td><code>" + esc(s.runtime) + "</code></td></tr>"
      ).join("") || '<tr><td colspan="4">No scheduled runs in window</td></tr>';

      document.getElementById("doc-summary").textContent =
        (doc.summary.pass || 0) + " pass · " + (doc.summary.warn || 0) + " warn · " + (doc.summary.fail || 0) + " fail";
      document.getElementById("doc-body").innerHTML = (doc.findings || []).map((f) => {
        const cls = f.status === "pass" ? "pill-pass" : (f.status === "warn" ? "pill-warn" : "pill-fail");
        return '<tr><td><span class="pill ' + cls + '">' + esc(f.status.toUpperCase()) +
          '</span></td><td><code>' + esc(f.check) + '</code></td><td><code>' +
          esc(f.file || "-") + '</code></td><td>' + esc(f.message) + '</td></tr>';
      }).join("");
    }

    document.getElementById("refresh-btn").addEventListener("click", loadSnapshot);
    document.getElementById("toggle-auto").addEventListener("click", (e) => {
      autoRefresh = !autoRefresh;
      e.currentTarget.textContent = autoRefresh ? "Auto-refresh: 30s" : "Auto-refresh: Off";
    });
    window.addEventListener("keydown", (e) => {
      if ((e.key === "r" || e.key === "R") && !e.metaKey && !e.ctrlKey && !e.altKey) loadSnapshot();
    });
    loadSnapshot();
    window.setInterval(() => { if (autoRefresh) loadSnapshot(); }, 30000);
  </script>
</body>
</html>
`
