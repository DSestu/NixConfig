// T3 Code project colors: finds the open project, tints it, adds the picker.
// Every T3 hook lives in SEL; when T3 renames one, fix it here.
const SEL = {
  header: "header[data-chat-header]",
  projectButton: 'header[data-chat-header] button[aria-label^="New thread in "]',
  conversation: '[data-workspace-area="conversation"]',
  composer: "[data-chat-composer-surface]",
  threadList: '[data-slot="sidebar-inner"]',
  // Thread rows in every sidebar layout (cards, slim, grouped by project).
  row: '[data-sidebar-row][role="button"][aria-label]:not([data-sidebar-row$=":more"])',
};
// Not in SEL: a sidebar that is not grouped by project has no folders.
const FOLDER = '[data-testid="sidebar-project-folder"]';
const FOLDER_KEY = "folder:"; // start of a folder's data-sidebar-row
const PET_MS = 3000;
const PROJECT_PREFIX = "New thread in ";
// Status label inside a row: T3's own text node holds "Working", "Done"...
// Not in SEL: a sidebar with no running thread has none.
const STATUS_LABEL = "span.inline-flex.font-medium";
const STATUS_ONCE = new Set(["failed", "woke", "done"]);
const SECTION_ONCE = { pinned: "pinned", working: "shelf", settled: "settled" };
const PLAY_MS = 1600; // longest one-off is 1.4 s
const LOG = "[t3-project-colors]";

const root = document.documentElement;
let picks = {};
let defaults = { tint: PC.DEFAULT_TINT, projects: {} };
let integrators = []; // PET.briefs of the integrators on this machine
let homes = {}; // integrator thread id -> its folder's data-sidebar-row, for when the folder is closed
let pending = false;
const changed = PC.changeTracker();

const asset = (path) => fetch(chrome.runtime.getURL(path), { cache: "no-store" });

async function init() {
  const [loadedDefaults, stored, css] = await Promise.all([
    asset("defaults.json").then((r) => r.json()).catch((e) => {
      console.warn(LOG, "defaults.json unreadable, using none:", e);
      return defaults;
    }),
    chrome.storage.local.get(["picks", "homes"]),
    asset("project-colors.css").then((r) => r.text()),
  ]);
  defaults = loadedDefaults;
  picks = stored.picks ?? {};
  homes = stored.homes ?? {};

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
    attributeFilter: ["aria-label", "aria-current", "data-sidebar-section"],
    characterData: true, // "Setting up" -> "Working" -> "Goal" keep the same icon
  });
  // Theme and light/dark switches change the thread list's color.
  new MutationObserver(schedule).observe(root, { attributes: true, attributeFilter: ["class", "data-theme-id"] });
  chrome.storage.onChanged.addListener((changes, area) => {
    if (area === "local" && changes.picks) {
      picks = changes.picks.newValue ?? {};
      schedule();
    }
  });
  schedule();
  setTimeout(checkHooks, 5000);
  askIntegrators();
  setInterval(askIntegrators, PET_MS);
  document.addEventListener("visibilitychange", askIntegrators);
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

  // The chat fades out of the thread list's color (see project-colors.css).
  const list = document.querySelector(SEL.threadList);
  const edge = list ? getComputedStyle(list).backgroundColor : "";
  if (root.style.getPropertyValue("--pc-edge") !== edge) root.style.setProperty("--pc-edge", edge);

  placePets(); // first: it hides rows, and hidden rows must not count below
  const rows = [...document.querySelectorAll(SEL.row)].filter((row) => !row.closest("[data-pc-integrator]"));
  const keys = rows.map((row) => {
    const rowColor = PC.resolveColor(PC.projectFromRowLabel(row.getAttribute("aria-label")), picks, defaults);
    setColor(row, "--pc-row", "data-pc-row", rowColor);
    if (!rowColor) return null;
    // Rows only merge inside one sidebar group (a project folder when grouped).
    return `${row.dataset.sidebarParent ?? ""}|${rowColor}`;
  });
  rows.forEach(animateRow);
  PC.runEdges(keys).forEach(({ first, last }, i) => {
    toggleIfChanged(rows[i], "data-pc-first", first);
    toggleIfChanged(rows[i], "data-pc-last", last);
  });
  placeSwatch(project, color);
}

async function askIntegrators() {
  if (document.hidden) return;
  try {
    const next = (await chrome.runtime.sendMessage("integrators")) ?? [];
    if (JSON.stringify(next) === JSON.stringify(integrators)) return;
    integrators = next;
  } catch {
    if (!integrators.length) return;
    integrators = []; // the extension was reloaded or removed: give T3 its rows back
  }
  schedule();
}

// The integrator's thread leaves the list and sits on its project's line.
function placePets() {
  const folders = new Map();
  for (const li of document.querySelectorAll(FOLDER)) {
    const key = li.querySelector("[data-project-folder]")?.dataset.sidebarRow;
    if (key) folders.set(key, li);
  }
  const allRows = [...document.querySelectorAll(SEL.row)];
  const hidden = new Set();
  const used = new Set();
  for (const brief of folders.size ? integrators : []) {
    const row = allRows.find((r) => r.dataset.sidebarRow.endsWith(brief.threadId));
    const parent = row?.dataset.sidebarParent ?? "";
    if (parent.startsWith(FOLDER_KEY) && homes[brief.threadId] !== parent) {
      homes = { ...homes, [brief.threadId]: parent };
      chrome.storage.local.set({ homes }).catch((e) => console.error(LOG, "could not save the pet's project:", e));
    }
    const item = row?.closest("li[data-thread-item]");
    const folder = folders.get(homes[brief.threadId]);
    const look = PET.look(brief, row ? statusOf(row).kind : null);
    // Pinned or settled by the user: that place wins.
    if (!folder || !look || used.has(folder) || ["pinned", "settled"].includes(item?.dataset.sidebarSection)) continue;
    used.add(folder);
    if (item) hidden.add(item);
    paintPet(folder, brief, look, row);
  }
  for (const li of document.querySelectorAll("[data-pc-integrator]")) if (!hidden.has(li)) li.removeAttribute("data-pc-integrator");
  for (const li of hidden) toggleIfChanged(li, "data-pc-integrator", true);
  for (const pet of document.querySelectorAll(".pc-pet")) {
    if (used.has(pet.parentElement)) continue;
    pet.parentElement.removeAttribute("data-pc-home");
    pet.nextElementSibling.remove(); // its dashboard link
    pet.remove();
  }
}

function paintPet(folder, brief, { pose, text, topic, asks }, row) {
  let pet = folder.querySelector(":scope > .pc-pet");
  if (!pet) {
    pet = document.createElement("a");
    pet.className = "pc-pet";
    const words = document.createElement("span");
    const drawing = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    drawing.setAttribute("viewBox", "-50 -50 100 100");
    drawing.setAttribute("aria-hidden", "true");
    pet.append(words, drawing);
    pet.addEventListener("click", openIntegrator);
    folder.append(pet, createDashboardLink());
    folder.setAttribute("data-pc-home", "");
  }
  const project = folder.querySelector("[data-sidebar-action-for]")?.getAttribute("aria-label")?.slice(PROJECT_PREFIX.length);
  setColor(pet, "--pc-row", "data-pc-tinted", PC.resolveColor(project, picks, defaults));
  setAttr(pet, "data-thread", brief.threadId);
  // The link is https://app.t3.codes/threads/<environment>/<thread>; here the page is /<environment>/<thread>.
  setAttr(pet, "href", `/${brief.link?.split("/").at(-2)}/${brief.threadId}`);
  const doing = topic ? `${text} ${topic}` : text;
  setAttr(pet, "aria-label", `Integrator of ${project ?? "this project"}: ${doing}`);
  setAttr(pet, "title", `Integrator: ${doing}`);
  setAttr(pet, "aria-current", row?.getAttribute("aria-current") ?? null);
  toggleIfChanged(pet, "data-asks", Boolean(asks));
  const dashboard = pet.nextElementSibling;
  setAttr(dashboard, "href", brief.page);
  setAttr(dashboard, "aria-label", `Open the integrator's dashboard for ${project ?? "this project"}`);
  const [words, drawing] = pet.children;
  if (words.textContent !== text) words.textContent = text;
  if (pet.dataset.pose !== pose) {
    pet.dataset.pose = pose;
    drawing.replaceChildren();
    draw(PET.POSES[pose], drawing);
  }
}

// Lies over the pet's word and shows on hover, so the project name keeps its room.
function createDashboardLink() {
  const link = document.createElement("a");
  link.className = "pc-dash";
  link.target = "_blank";
  link.rel = "noopener";
  link.title = "Open the integrator's dashboard";
  const icon = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  icon.setAttribute("viewBox", "0 0 24 24");
  icon.setAttribute("aria-hidden", "true");
  draw([[3, 3, 9], [14, 3, 5], [14, 12, 9], [3, 16, 5]].map(([x, y, height]) => ["rect", { x, y, width: 7, height, rx: 1.5 }]), icon);
  link.append(icon);
  return link;
}

function draw(parts, parent) {
  for (const [tag, attrs, ...inner] of parts) {
    const node = document.createElementNS("http://www.w3.org/2000/svg", tag);
    for (const [name, value] of Object.entries(attrs)) node.setAttribute(name, value);
    parent.append(node);
    draw(inner, node);
  }
}

// T3's own row opens the thread without a page load. It is missing while the
// folder is closed; then the link does it.
function openIntegrator(event) {
  if (event.button || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
  const id = event.currentTarget.dataset.thread;
  const row = [...document.querySelectorAll(SEL.row)].find((r) => r.dataset.sidebarRow.endsWith(id));
  if (!row) return;
  event.preventDefault();
  row.click();
}

function statusOf(row) {
  for (const label of row.querySelectorAll(STATUS_LABEL)) {
    const text = [...label.childNodes].filter((n) => n.nodeType === Node.TEXT_NODE).map((n) => n.textContent).join("");
    const kind = PC.statusKind(text);
    if (kind) return { label, kind };
  }
  return { label: null, kind: null };
}

// Marks the row with its status kind and section; CSS animates on those.
function animateRow(row) {
  const { label, kind } = statusOf(row);
  setAttr(row, "data-pc-status", kind);
  if (label) {
    toggleIfChanged(label, "data-pc-status-label", true);
    const color = getComputedStyle(label).color; // T3's own status color, theme-aware
    if (row.style.getPropertyValue("--pc-st") !== color) row.style.setProperty("--pc-st", color);
  }
  const section = row.closest("li[data-thread-item]")?.dataset.sidebarSection ?? null;
  setAttr(row, "data-pc-section", section);

  const key = row.dataset.sidebarRow;
  if (!key) return;
  if (changed(`s:${key}`, kind) && STATUS_ONCE.has(kind)) play(row, kind);
  if (changed(`p:${key}`, section) && SECTION_ONCE[section]) play(row, SECTION_ONCE[section]);
}

// One-offs: a token in data-pc-play for PLAY_MS, then removed.
function play(row, token) {
  const tokens = (row.dataset.pcPlay ?? "").split(" ").filter((t) => t && t !== token);
  row.dataset.pcPlay = [...tokens, token].join(" ");
  setTimeout(() => {
    const rest = (row.dataset.pcPlay ?? "").split(" ").filter((t) => t && t !== token);
    if (rest.length) row.dataset.pcPlay = rest.join(" ");
    else delete row.dataset.pcPlay;
  }, PLAY_MS);
}

function setAttr(el, attr, value) {
  if (value === null) {
    if (el.hasAttribute(attr)) el.removeAttribute(attr);
  } else if (el.getAttribute(attr) !== value) el.setAttribute(attr, value);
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
