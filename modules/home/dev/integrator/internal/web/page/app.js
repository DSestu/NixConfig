"use strict";
// Thread text is untrusted: it only ever reaches the page through textContent.

const $ = (id) => document.getElementById(id);
const SHORT_HISTORY = 8;

const STATUS = {
  preparing: "Setting up", queued: "Queued", starting: "Starting", running: "Working", waiting: "Waiting",
  idle: "Idle", completed: "Done", interrupted: "Interrupted", failed: "Failed", cancelled: "Cancelled", rolled_back: "Rolled back",
};
const BUSY = new Set(["preparing", "queued", "starting", "running", "waiting"]);
const REASON = {
  input: "Waiting for your answer", request: "Waiting for your approval", failed: "The run failed. Open it to retry or stop.",
};
const FILE = { A: "added", M: "modified", D: "deleted", R: "renamed", T: "type changed", C: "copied", U: "conflict", "?": "new" };
// 24-unit outlines, one stroke weight.
const ICON = {
  needs: "M12 3 2.5 20h19L12 3Zm0 7v4.5m0 2.7v.1",
  working: "M12 3a9 9 0 1 0 9 9",
  waiting: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18Zm0 4.5V12l3 2",
  paused: "M9 6v12m6-12v12",
  finished: "m5 12.5 4.5 4.5L19 7.5",
  clash: "M4 5c8 0 8 14 16 14M4 19c3 0 5-2 6.5-4.5M20 5c-3 0-5 2-6.5 4.5",
  expand: "m7 10 5 5 5-5",
};

let snapshot = null;
let lost = false;
let allHistory = false;
let source = null;
const rows = new Map(); // agent id -> its elements, kept so open rows and focus survive updates

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function setText(node, text) {
  if (node.textContent !== text) node.textContent = text;
  node.hidden = text === "";
}

function icon() {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  const path = document.createElementNS(ns, "path");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  for (const [k, v] of Object.entries({ fill: "none", stroke: "currentColor", "stroke-width": "2", "stroke-linecap": "round", "stroke-linejoin": "round" })) {
    path.setAttribute(k, v);
  }
  svg.append(path);
  return svg;
}

function ago(when) {
  const s = Math.max(0, (Date.now() - new Date(when)) / 1000);
  if (!Number.isFinite(s)) return "";
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)} min`;
  if (s < 86400) return `${Math.floor(s / 3600)} h`;
  return `${Math.floor(s / 86400)} d`;
}

const plural = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;

function groupOf(a) {
  if (a.needsYou) return "needs";
  if (BUSY.has(a.status)) return "working";
  const own = a.worktree && !a.sharedCheckout;
  if (own && !a.settled && (a.worktree.files.length > 0 || a.worktree.ahead > 0 || a.worktree.error)) return "paused";
  return "finished";
}

function place(a) {
  const w = a.worktree;
  if (!w) return ["", ""];
  const branch = w.detached ? "no branch" : w.branch;
  if (a.sharedCheckout) return [branch, "Main checkout, shared"];
  if (w.error) return [branch, "Could not read this worktree"];
  const facts = [w.files.length ? `${plural(w.files.length, "file")} changed` : "No changes"];
  if (w.ahead) facts.push(`${w.ahead} ahead`);
  if (w.behind) facts.push(`${w.behind} behind`);
  return [branch, facts.join(", ")];
}

function titleOf(a) {
  return a.title || a.worktree?.branch || a.worktree?.path.split("/").pop() || "Untitled";
}

function openLink() {
  const a = el("a", "open", "Open in T3");
  a.target = "_blank";
  a.rel = "noreferrer";
  return a;
}

function createRow() {
  const r = {
    li: el("li", "row"), details: el("details"), summary: el("summary"), icon: icon(),
    title: el("div", "title"), goal: el("div", "summary"), activity: el("div", "activity"), branch: el("div", "branch"), facts: el("div"), when: el("div", "when"),
    clash: el("div", "clash"), subagents: el("ul", "subagents"),
    more: el("div", "more"), message: el("p", "message"), files: el("ul", "files"), note: el("p", "note"), links: [openLink(), openLink()],
  };
  const main = el("div");
  main.append(r.title, r.goal, r.activity, r.clash);
  const where = el("div", "place");
  where.append(r.branch, r.facts);
  const expand = icon();
  expand.classList.add("expand");
  expand.firstChild.setAttribute("d", ICON.expand);
  r.summary.append(r.icon, main, where, r.when, expand);
  // Scrollable, so the keyboard must be able to reach them.
  r.message.tabIndex = r.files.tabIndex = 0;
  r.files.setAttribute("aria-label", "Changed files");
  r.subagents.setAttribute("aria-label", "Subagents");
  r.more.append(r.message, r.subagents, r.files, r.note, r.links[0]);
  r.details.append(r.summary, r.more);
  r.li.append(r.details, r.links[1]);
  return r;
}

function updateRow(r, a, group) {
  const state = a.threadId ? STATUS[a.status] || a.status || "Unknown" : "No thread found";
  r.li.dataset.group = group;
  r.li.toggleAttribute("data-spin", group === "working" && a.status !== "waiting" && a.status !== "queued");
  const still = group === "working" && (a.status === "waiting" || a.status === "queued");
  r.icon.firstChild.setAttribute("d", ICON[still ? "waiting" : group]);
  setText(r.title, titleOf(a));
  setText(r.activity, group === "needs" ? REASON[a.needsReason] || "Needs you" : 
    a.status === "running" && a.activity ? a.activity : [state, a.activity].filter(Boolean).join(": "));
  const summary = snapshot.plan.summaries[a.id];
  // A summary is written now and then; say so when it is old.
  const old = summary && Date.now() - new Date(summary.at) > 30 * 60000;
  setText(r.goal, summary ? summary.text + (old ? ` (${ago(summary.at)} ago)` : "") : "");
  const clashes = a.sharedCheckout ? [] : conflictsOf(a.worktree?.path);
  setText(r.clash, clashes.length ? `Will conflict with ${clashes.map((p) => nameOfTree(p)).join(", ")}` : "");
  const helpers = snapshot.plan.subagents.filter((s) => s.parentId === a.id);
  r.subagents.hidden = helpers.length === 0;
  r.subagents.replaceChildren(...helpers.map((s) => el("li", "", `Subagent: ${s.title}${s.status ? ` (${(STATUS[s.status] || s.status).toLowerCase()})` : ""}`)));
  const [branch, facts] = place(a);
  setText(r.branch, branch === titleOf(a) ? "" : branch);
  r.branch.title = branch;
  setText(r.facts, facts);
  r.updatedAt = a.updatedAt;
  setText(r.when, a.updatedAt ? ago(a.updatedAt) : "");

  setText(r.message, a.lastMessage);
  const files = a.sharedCheckout ? [] : a.worktree?.files || [];
  const key = JSON.stringify(files);
  if (r.fileKey !== key) {
    r.fileKey = key;
    r.files.replaceChildren(...files.map((f) => {
      const li = el("li");
      li.append(el("span", "", FILE[f.status] || f.status), el("div", "", f.path + (f.uncommitted ? " (not committed)" : "")));
      return li;
    }));
  }
  r.files.hidden = files.length === 0;
  const notes = [];
  if (a.worktree?.error) notes.push(`Git said: ${a.worktree.error}`);
  if (a.worktree) notes.push(a.worktree.path);
  if (a.provider) notes.push([a.provider, a.model].filter(Boolean).join(", "));
  setText(r.note, notes.join(" · "));
  for (const link of r.links) {
    const ok = a.link.startsWith("https://");
    link.hidden = !ok;
    if (ok) link.href = a.link;
    link.setAttribute("aria-label", `Open ${titleOf(a)} in T3`);
  }
}

const conflictsOf = (path) => snapshot.overlaps.filter((o) => o.conflict && (o.a === path || o.b === path)).map((o) => (o.a === path ? o.b : o.a));

function nameOfTree(path) {
  if (path === snapshot.root) return "the main checkout";
  const a = snapshot.agents.find((x) => x.worktree?.path === path && !x.sharedCheckout);
  return a ? titleOf(a) : path.split("/").pop();
}

// Opens an agent's row wherever it is on the page.
function reveal(id) {
  const r = rows.get(id);
  if (!r) return;
  if ($("finished").contains(r.li)) $("finished").open = true;
  r.details.open = true;
  r.li.scrollIntoView({ block: "center" });
  r.summary.focus({ preventScroll: true });
}

function agentButton(a) {
  const b = el("button", "agent", titleOf(a));
  b.type = "button";
  b.dataset.agent = a.id;
  return b;
}

// Rebuilds a part only when its content changed, so focus and open folds survive.
function rebuild(node, content, build) {
  const key = JSON.stringify(content);
  if (node.dataset.key === key) return;
  node.dataset.key = key;
  node.replaceChildren(...build());
}

function renderConflicts() {
  const trees = new Set(snapshot.agents.filter((a) => a.worktree && !a.settled && a.worktree.files.length).map((a) => a.worktree.path));
  const box = $("conflicts");
  // One worktree cannot conflict with anything.
  box.hidden = trees.size < 2 && !snapshot.predictError;
  const show = (list, overlaps) => {
    const items = overlaps.map((o) => ({ ...o, names: [nameOfTree(o.a), nameOfTree(o.b)] }));
    rebuild(list, items, () => items.map((o) => {
      const li = el("li");
      const text = el("div");
      const title = el("div", "title", `${o.names[0]} and ${o.names[1]}`);
      const names = o.files.slice(0, 5).join(", ");
      text.append(title, el("div", "paths", o.files.length > 5 ? `${names} and ${o.files.length - 5} more` : names));
      const svg = icon();
      svg.firstChild.setAttribute("d", ICON.clash);
      li.append(svg, text);
      return li;
    }));
    list.hidden = items.length === 0;
  };
  const hard = snapshot.overlaps.filter((o) => o.conflict);
  const soft = snapshot.overlaps.filter((o) => !o.conflict);
  show(box.querySelector(".pairs"), hard);
  show($("close").querySelector(".pairs"), soft);
  $("close").hidden = soft.length === 0;
  setText($("close").querySelector("span"), `${plural(soft.length, "pair")} ${soft.length === 1 ? "shares" : "share"} files but ${soft.length === 1 ? "merges" : "merge"} cleanly`);
  setText($("conflicts-title"), hard.length ? `Conflicts ahead (${hard.length})` : "Conflicts ahead");
  const empty = box.querySelector(".empty");
  setText(empty, snapshot.predictError ? "Some worktrees could not be compared, so conflicts may be missing." : hard.length ? "" : "No conflicts between the open worktrees.");
  empty.title = snapshot.predictError;
}

function renderRoutes() {
  const byId = new Map(snapshot.agents.map((a) => [a.id, a]));
  const topics = snapshot.plan.topics
    .map((t) => ({ ...t, people: t.members.map((id) => byId.get(id)).filter((a) => a && !a.settled) }))
    .filter((t) => t.people.length > 0);
  const planned = new Set(topics.flatMap((t) => t.members));
  const missing = snapshot.agents.filter((a) => a.worktree && !a.sharedCheckout && !a.integrator && !planned.has(a.id) && groupOf(a) !== "finished");
  const planner = snapshot.agents.some((a) => a.integrator);
  $("routes").hidden = topics.length === 0 && !(planner && missing.length);
  setText($("unplanned"), missing.length ? `Not planned yet: ${missing.map(titleOf).join(", ")}` : "");
  $("routes").querySelector(".empty").hidden = topics.length === 0;
  const view = topics.map((t) => [t.id, t.title, t.branch, t.target, t.after, t.why, t.people.map((a) => [a.id, titleOf(a)])]);
  rebuild($("routes").querySelector(".topics"), view, () => topics.map((t) => {
    const box = el("article", "topic");
    const head = el("h3", "", t.title);
    const route = el("div", "route");
    const from = el(t.branch && t.people.length > 1 ? "ol" : "ul", "from");
    from.setAttribute("aria-label", t.branch ? "Merged in this order" : "Work");
    from.append(...t.people.map((a) => { const li = el("li"); li.append(agentButton(a)); return li; }));
    route.append(from);
    if (t.branch) route.append(el("div", "stop", t.branch));
    route.append(el("div", "stop target", t.target));
    box.append(head, route);
    const first = t.after && topics.find((x) => x.id === t.after);
    const why = [first ? `Waits for “${first.title}” to land.` : "", t.why].filter(Boolean).join(" ");
    if (why) box.append(el("p", "note", why));
    return box;
  }));
}

// Puts nodes in order, moving only those out of place: moving a node drops its focus.
function arrange(list, nodes) {
  const keep = new Set(nodes);
  for (const child of [...list.children]) if (!keep.has(child)) child.remove();
  nodes.forEach((node, i) => { if (list.children[i] !== node) list.insertBefore(node, list.children[i] || null); });
}

function renderAgents(agents) {
  const groups = { needs: [], working: [], paused: [], finished: [] };
  const seen = new Set();
  const newest = [...agents].sort((a, b) => (b.updatedAt || "").localeCompare(a.updatedAt || ""));
  // Busy agents refresh constantly; ordering them by age would make rows jump.
  const steady = [...agents].sort((a, b) => titleOf(a).localeCompare(titleOf(b)));
  for (const [list, wanted] of [[steady, ["needs", "working"]], [newest, ["paused", "finished"]]]) {
    for (const a of list) {
      if (a.integrator && !a.needsYou) continue; // shown in the header
      const group = groupOf(a);
      if (!wanted.includes(group)) continue;
      seen.add(a.id);
      if (!rows.has(a.id)) rows.set(a.id, createRow());
      const r = rows.get(a.id);
      updateRow(r, a, group);
      groups[group].push(r.li);
    }
  }
  for (const id of rows.keys()) if (!seen.has(id)) rows.delete(id);
  for (const [name, nodes] of Object.entries(groups)) {
    const box = $(name);
    const list = box.querySelector(".rows");
    arrange(list, nodes);
    list.hidden = nodes.length === 0;
    const empty = box.querySelector(".empty");
    if (empty) empty.hidden = nodes.length > 0;
    else box.hidden = nodes.length === 0;
  }
  setText($("needs-title"), groups.needs.length ? `${groups.needs.length} ${groups.needs.length === 1 ? "agent needs" : "agents need"} you` : "Needs you");
  setText($("working-title"), groups.working.length ? `Working (${groups.working.length})` : "Working");
  setText($("finished").querySelector("h2"), `Finished (${groups.finished.length})`);
  document.title = `${groups.needs.length ? `(${groups.needs.length}) ` : ""}${snapshot.repo.split("/").pop()} integrator`;
}

function renderHistory(history) {
  const shown = allHistory ? history : history.slice(0, SHORT_HISTORY);
  $("history").querySelector(".events").replaceChildren(...shown.map((e) => {
    const li = el("li");
    const time = el("time", "", ago(e.at));
    time.dateTime = e.at;
    time.title = new Date(e.at).toLocaleString();
    const text = el("span");
    if (e.title) text.append(el("b", "", e.title), " ");
    text.append(e.text);
    li.append(time, text);
    return li;
  }));
  $("history").querySelector(".empty").hidden = history.length > 0;
  setText($("more"), history.length <= SHORT_HISTORY ? "" : allHistory ? "Show recent only" : `Show all ${history.length}`);
}

function renderHealth() {
  let notice = "";
  if (lost) {
    notice = "Lost contact with the integrator. Retrying. If this lasts, start it again from its thread.";
  } else if (snapshot?.t3Error) {
    const since = snapshot.t3SeenAt ? ` Agents are shown as of ${ago(snapshot.t3SeenAt)}${ago(snapshot.t3SeenAt) === "just now" ? "" : " ago"}.` : "";
    notice = `T3 Code is not answering.${since} Check that T3 Code is running.`;
  }
  setText($("notice"), notice);
  const self = snapshot?.agents.find((a) => a.integrator);
  const planning = self && BUSY.has(self.status) && !self.needsYou;
  setText($("live"), lost ? "Offline" : snapshot?.t3Error ? "Outdated" : planning ? "Live, planning" : snapshot ? "Live" : "Connecting");
}

function render() {
  renderHealth();
  if (!snapshot) return;
  $("main").setAttribute("aria-busy", "false");
  setText($("repo"), snapshot.repo);
  renderAgents(snapshot.agents);
  renderConflicts();
  renderRoutes();
  renderHistory(snapshot.history);
}

function connect() {
  source?.close();
  source = new EventSource("api/events");
  source.onmessage = (e) => { lost = false; snapshot = JSON.parse(e.data); render(); };
  source.onopen = () => { lost = false; renderHealth(); };
  source.onerror = () => {
    lost = true;
    renderHealth();
    // The browser retries by itself, except after a refused request.
    if (source.readyState === EventSource.CLOSED) setTimeout(connect, 5000);
  };
}

$("more").addEventListener("click", () => { allHistory = !allHistory; renderHistory(snapshot.history); });
$("routes").addEventListener("click", (e) => {
  const button = e.target.closest("[data-agent]");
  if (button) reveal(button.dataset.agent);
});
// The watcher slows down when nobody is looking.
document.addEventListener("visibilitychange", () => {
  if (document.hidden) { source?.close(); source = null; } else if (!source) connect();
});
setInterval(() => {
  for (const r of rows.values()) if (r.updatedAt) setText(r.when, ago(r.updatedAt));
  for (const t of document.querySelectorAll(".events time")) setText(t, ago(t.dateTime));
  renderHealth();
}, 15000);
if (!document.hidden) connect();
