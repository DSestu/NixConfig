// T3 Code project colors: finds the open project, tints it, adds the picker.
// Every T3 hook lives in SEL; when T3 renames one, fix it here.
const SEL = {
  header: "header[data-chat-header]",
  projectButton: 'header[data-chat-header] button[aria-label^="New thread in "]',
  conversation: '[data-workspace-area="conversation"]',
  composer: "[data-chat-composer-surface]",
  // Thread rows in every sidebar layout (cards, slim, grouped by project).
  row: '[data-sidebar-row][role="button"][aria-label]:not([data-sidebar-row$=":more"])',
};
const PROJECT_PREFIX = "New thread in ";
const LOG = "[t3-project-colors]";

const root = document.documentElement;
let picks = {};
let defaults = { tint: PC.DEFAULT_TINT, projects: {} };
let pending = false;

const asset = (path) => fetch(chrome.runtime.getURL(path), { cache: "no-store" });

async function init() {
  const [loadedDefaults, stored, css] = await Promise.all([
    asset("defaults.json").then((r) => r.json()).catch((e) => {
      console.warn(LOG, "defaults.json unreadable, using none:", e);
      return defaults;
    }),
    chrome.storage.local.get("picks"),
    asset("project-colors.css").then((r) => r.text()),
  ]);
  defaults = loadedDefaults;
  picks = stored.picks ?? {};

  const style = document.createElement("style");
  style.id = "pc-style";
  style.textContent = css;
  document.head.append(style);
  const tint = PC.clampTint(defaults.tint);
  root.style.setProperty("--pc-tint", `${tint}%`);
  root.style.setProperty("--pc-tint-n", String(tint)); // unitless, for the dark-mode multiplier

  new MutationObserver(schedule).observe(document.body, {
    childList: true,
    subtree: true,
    attributes: true,
    attributeFilter: ["aria-label"],
  });
  chrome.storage.onChanged.addListener((changes, area) => {
    if (area === "local" && changes.picks) {
      picks = changes.picks.newValue ?? {};
      schedule();
    }
  });
  schedule();
  setTimeout(checkHooks, 5000);
}

function schedule() {
  if (pending) return;
  pending = true;
  requestAnimationFrame(update);
}

function currentProject() {
  const label = document.querySelector(SEL.projectButton)?.getAttribute("aria-label");
  return label ? label.slice(PROJECT_PREFIX.length) || null : null;
}

// Writes only on change, so our own DOM writes don't keep the observer busy.
function setColor(el, prop, attr, color) {
  if (color) {
    if (el.style.getPropertyValue(prop) !== color) el.style.setProperty(prop, color);
    if (el.getAttribute(attr) === null) el.setAttribute(attr, "");
  } else if (el.getAttribute(attr) !== null) {
    el.style.removeProperty(prop);
    el.removeAttribute(attr);
  }
}

function update() {
  pending = false;
  const project = currentProject();
  const color = PC.resolveColor(project, picks, defaults);
  setColor(root, "--pc-color", "data-pc-project", color);

  const rows = [...document.querySelectorAll(SEL.row)];
  const keys = rows.map((row) => {
    const rowColor = PC.resolveColor(PC.projectFromRowLabel(row.getAttribute("aria-label")), picks, defaults);
    setColor(row, "--pc-row", "data-pc-row", rowColor);
    if (!rowColor) return null;
    // Rows only merge inside one sidebar group (a project folder when grouped).
    return `${row.dataset.sidebarParent ?? ""}|${rowColor}`;
  });
  PC.runEdges(keys).forEach(({ first, last }, i) => {
    toggleIfChanged(rows[i], "data-pc-first", first);
    toggleIfChanged(rows[i], "data-pc-last", last);
  });
  placeSwatch(project, color);
}

function toggleIfChanged(el, attr, on) {
  if (el.hasAttribute(attr) !== on) el.toggleAttribute(attr, on);
}

function placeSwatch(project, color) {
  let swatch = document.getElementById("pc-swatch");
  const button = document.querySelector(SEL.projectButton);
  if (!button || !project) {
    swatch?.remove();
    return;
  }
  if (!swatch) swatch = createSwatch();
  if (swatch.previousElementSibling !== button) button.after(swatch);
  swatch.dataset.project = project;
  swatch.setAttribute("aria-label", `Color for project ${project} (Alt+click: reset)`);
  swatch.title = `Color for ${project} — Alt+click resets to the default`;
  swatch.toggleAttribute("data-empty", !color);
  // Don't fight the user while the picker is open.
  if (document.activeElement !== swatch) swatch.value = color ?? "#808080";
}

function createSwatch() {
  const swatch = document.createElement("input");
  swatch.type = "color";
  swatch.id = "pc-swatch";
  // Live preview while dragging in the picker; saved once it closes.
  swatch.addEventListener("input", () => {
    picks = { ...picks, [swatch.dataset.project]: swatch.value };
    schedule();
  });
  swatch.addEventListener("change", () => save({ ...picks, [swatch.dataset.project]: swatch.value }));
  swatch.addEventListener("click", (event) => {
    if (!event.altKey) return;
    event.preventDefault();
    const { [swatch.dataset.project]: _removed, ...rest } = picks;
    save(rest);
  });
  return swatch;
}

function save(next) {
  picks = next;
  schedule();
  chrome.storage.local.set({ picks: next }).catch((e) => console.error(LOG, "could not save color:", e));
}

function checkHooks() {
  const missing = Object.entries(SEL)
    .filter(([, selector]) => !document.querySelector(selector))
    .map(([name]) => name);
  if (missing.length) {
    console.warn(LOG, "T3 hooks not found, colors may not apply here:", missing.join(", "));
  }
}

init().catch((e) => console.error(LOG, "failed to start:", e));
