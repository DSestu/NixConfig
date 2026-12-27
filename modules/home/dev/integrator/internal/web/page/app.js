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
  if (own && !a.settled && (a.worktree.files.length > 0 || a.worktree.ahead > 0)) return "paused";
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
    title: el("div", "title"), activity: el("div", "activity"), branch: el("div", "branch"), facts: el("div"), when: el("div", "when"),
    more: el("div", "more"), message: el("p", "message"), files: el("ul", "files"), note: el("p", "note"), links: [openLink(), openLink()],
  };
  const main = el("div");
  main.append(r.title, r.activity);
  const where = el("div", "place");
  where.append(r.branch, r.facts);
  const expand = icon();
  expand.classList.add("expand");
  expand.firstChild.setAttribute("d", ICON.expand);
  r.summary.append(r.icon, main, where, r.when, expand);
  // Scrollable, so the keyboard must be able to reach them.
  r.message.tabIndex = r.files.tabIndex = 0;
  r.files.setAttribute("aria-label", "Changed files");
  r.more.append(r.message, r.files, r.note, r.links[0]);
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
  setText($("live"), lost ? "Offline" : snapshot?.t3Error ? "Outdated" : snapshot ? "Live" : "Connecting");
}

function render() {
  renderHealth();
  if (!snapshot) return;
  $("main").setAttribute("aria-busy", "false");
  setText($("repo"), snapshot.repo);
  renderAgents(snapshot.agents);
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
