import "./styles.css";
import { DASHBOARD_LOGS, HARNESS_ITEMS, type LogFilter } from "./data";
import { mountHeroSchematic } from "./hero-schematic";

// 1. Mount & animate Hero SVG pipeline schematic
const heroMount = document.getElementById("hero-schematic");
if (heroMount) {
  mountHeroSchematic(heroMount);
}

// 2. Mobile nav drawer
const mobileToggle = document.getElementById("mobile-nav-toggle");
const mobileNav = document.getElementById("mobile-nav");
if (mobileToggle && mobileNav) {
  mobileToggle.addEventListener("click", () => {
    const isHidden = mobileNav.hasAttribute("hidden");
    if (isHidden) {
      mobileNav.removeAttribute("hidden");
      mobileToggle.setAttribute("aria-expanded", "true");
    } else {
      mobileNav.setAttribute("hidden", "");
      mobileToggle.setAttribute("aria-expanded", "false");
    }
  });
  mobileNav.querySelectorAll("a").forEach((link) => {
    link.addEventListener("click", () => {
      mobileNav.setAttribute("hidden", "");
      mobileToggle.setAttribute("aria-expanded", "false");
    });
  });
}

// 3. Copy-to-clipboard CLI controls
for (const btn of document.querySelectorAll<HTMLButtonElement>("[data-copy]")) {
  btn.addEventListener("click", async () => {
    const cmd = btn.getAttribute("data-copy");
    if (!cmd) return;
    try {
      await navigator.clipboard.writeText(cmd);
    } catch {
      // Clipboard API may be unavailable in insecure contexts; still show feedback.
    }
    const label = btn.querySelector(".copy-label");
    btn.classList.add("is-copied");
    if (label) label.textContent = "Copied";
    window.setTimeout(() => {
      btn.classList.remove("is-copied");
      if (label) label.textContent = "Copy";
    }, 1600);
  });
}

// 4. Interactive Harness Matrix Accordion
let expandedId = "antigravity";
let showAllIndividually = false;

const harnessRowsEl = document.getElementById("harness-rows");
const toggleAllBtn = document.getElementById("toggle-all-harnesses");

function escapeHtml(text: string): string {
  return text
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;");
}

function renderHarnessRows(): void {
  if (!harnessRowsEl) return;

  const primaryIds = new Set(["codex", "claude-code", "antigravity", "muse", "deepseek", "opencode", "custom"]);
  const primary = HARNESS_ITEMS.filter((h) => primaryIds.has(h.id) && h.id !== "custom");
  const secondary = HARNESS_ITEMS.filter((h) => !primaryIds.has(h.id));
  const customItem = HARNESS_ITEMS.find((h) => h.id === "custom")!;

  const rows: string[] = [];

  const renderItem = (item: (typeof HARNESS_ITEMS)[number]) => {
    const isExpanded = expandedId === item.id;
    rows.push(`
      <div class="harness-row ${isExpanded ? "is-expanded" : ""}">
        <button
          type="button"
          class="harness-row-btn"
          data-harness-id="${item.id}"
          aria-expanded="${isExpanded}"
        >
          <span class="h-name">${escapeHtml(item.id)}</span>
          <span class="h-cmd">${escapeHtml(item.cliInvocation)}</span>
          <span class="h-auth">${escapeHtml(item.authLabel)}</span>
        </button>
        ${
          isExpanded
            ? `<div class="harness-detail">
                 <p>${escapeHtml(item.isolationSummary)}</p>
                 <pre class="harness-yaml"><code>${escapeHtml(item.yamlSnippet)}</code></pre>
               </div>`
            : ""
        }
      </div>
    `);
  };

  for (const item of primary) renderItem(item);

  if (showAllIndividually) {
    for (const item of secondary) renderItem(item);
  } else {
    rows.push(
      `<div class="harness-group-row">gemini &nbsp;·&nbsp; aider &nbsp;·&nbsp; goose &nbsp;·&nbsp; amp &nbsp;·&nbsp; cline &nbsp;·&nbsp; cursor &nbsp;·&nbsp; copilot</div>`,
    );
  }

  renderItem(customItem);
  harnessRowsEl.innerHTML = rows.join("");

  harnessRowsEl.querySelectorAll<HTMLButtonElement>("[data-harness-id]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const id = btn.getAttribute("data-harness-id");
      if (!id) return;
      expandedId = expandedId === id ? "" : id;
      renderHarnessRows();
    });
  });
}

if (toggleAllBtn) {
  toggleAllBtn.addEventListener("click", () => {
    showAllIndividually = !showAllIndividually;
    toggleAllBtn.textContent = showAllIndividually
      ? "Collapse secondary harness group −"
      : "Show all 14 adapters individually +";
    renderHarnessRows();
  });
}

renderHarnessRows();

// 5. Interactive Webhook & Cron Logs Filter in Section 4
let activeLogFilter: LogFilter = "all";
const logRowsEl = document.getElementById("dashboard-log-rows");
const filterChips = document.querySelectorAll<HTMLButtonElement>("[data-log-filter]");

function renderDashboardLogs(): void {
  if (!logRowsEl) return;
  const visible = DASHBOARD_LOGS.filter(
    (row) => activeLogFilter === "all" || row.category === activeLogFilter,
  );
  logRowsEl.innerHTML = visible
    .map((row) => {
      const badgeClass =
        row.outcome === "REJECTED" ? "pill-rejected" : "pill-ok";
      return `
        <div class="log-entry">
          <div>
            <div>
              <span class="log-source">${escapeHtml(row.sourceTag)}</span>
              <span class="log-target">${escapeHtml(row.target)}</span>
            </div>
            <div class="log-detail">${escapeHtml(row.detail)}</div>
          </div>
          <div class="log-right">
            <span class="${badgeClass}">${escapeHtml(row.outcome)}</span>
            <span>${escapeHtml(row.timeUtc)}</span>
          </div>
        </div>
      `;
    })
    .join("");
}

filterChips.forEach((chip) => {
  chip.addEventListener("click", () => {
    const f = chip.getAttribute("data-log-filter") as LogFilter | null;
    if (!f) return;
    activeLogFilter = f;
    filterChips.forEach((c) => {
      c.classList.toggle("is-active", c.getAttribute("data-log-filter") === f);
    });
    renderDashboardLogs();
  });
});

renderDashboardLogs();
