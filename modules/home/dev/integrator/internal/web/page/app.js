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
let toastTimer = 0;
const rows = new Map(); // agent id -> its elements, kept so open rows and focus survive updates

// Clicks are only useful while somebody can act on them.
const canAct = () => !lost && snapshot.agents.some((a) => a.integrator && !a.settled);
const asked = (match) => snapshot.controls.requests.find((r) => Object.entries(match).every(([k, v]) => (Array.isArray(v) ? v.includes(r[k]) : r[k] === v)));
const runOf = (topic) => snapshot.runs[topic] || {};
const linkOf = (topic) => snapshot.links[topic] || { merged: [], synced: [] };

async function act(control, request) {
  control.disabled = true;
  try {
    const res = await fetch("api/action", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Integrator-Token": document.querySelector("meta[name=integrator-token]").content },
      body: JSON.stringify(request),
    });
    if (!res.ok) throw new Error((await res.text()).trim());
    toast("");
    return true;
  } catch (err) {
    toast(err instanceof TypeError ? "The integrator did not answer, so nothing was changed." : err.message);
    return false;
  } finally {
    control.disabled = false;
  }
}

function toast(text) {
  clearTimeout(toastTimer);
  setText($("toast"), text);
  if (text) toastTimer = setTimeout(() => toast(""), 8000);
}

function button(text, focus, request) {
  const b = el("button", "", text);
  b.type = "button";
  b.dataset.focus = focus;
  if (request) b.addEventListener("click", () => act(b, request));
  return b;
}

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
    more: el("div", "more"), message: el("p", "message"), asked: el("p", "asked"), controls: el("div", "controls"), pause: el("button"), move: el("select"), files: el("ul", "files"), note: el("p", "note"), links: [openLink(), openLink()],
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
  r.pause.type = "button";
  r.pause.addEventListener("click", () => act(r.pause, { kind: r.pause.value, agent: r.id }));
  r.move.addEventListener("change", async () => {
    await act(r.move, { kind: "move", agent: r.id, topic: r.move.value });
    r.moveKey = ""; // back to what is really stored
    render();
  });
  r.moveLabel = el("label", "", "Topic");
  r.moveLabel.append(r.move);
  r.controls.append(r.pause, r.moveLabel);
  r.more.append(r.asked, r.message, r.subagents, r.files, r.note, r.controls);
  r.controls.append(r.links[0]);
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

  updateControls(r, a, group);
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

function updateControls(r, a, group) {
  r.id = a.id;
  const own = a.worktree && !a.sharedCheckout && !a.integrator;
  const pausing = asked({ agent: a.id, kind: ["pause", "resume"] });
  const moving = asked({ agent: a.id, kind: "move" });
  setText(r.asked, [
    pausing && `You asked to ${pausing.kind} this agent.`,
    moving && (moving.topic ? `You moved it to “${topicTitle(moving.topic)}”.` : "You gave it a topic of its own."),
  ].filter(Boolean).join(" ") + (pausing || moving ? " The integrator is on it." : ""));
  const kind = group === "working" ? "pause" : a.status === "interrupted" ? "resume" : "";
  r.pause.hidden = !canAct() || !own || !kind || pausing?.kind === kind;
  r.pause.value = kind;
  if (kind) r.pause.textContent = kind === "pause" ? "Pause" : "Resume";

  const topics = snapshot.plan.topics;
  const current = moving ? moving.topic || "" : topics.find((t) => t.members.includes(a.id))?.id;
  r.moveLabel.hidden = !canAct() || !own || topics.length === 0;
  const key = JSON.stringify([current, topics.map((t) => [t.id, t.title])]);
  if (r.moveKey === key || document.activeElement === r.move && r.moveKey) return;
  r.moveKey = key;
  const options = [...topics.filter((t) => runOf(t.id).state !== "merged" || t.id === current).map((t) => new Option(t.title, t.id)), new Option("A topic of its own", "")];
  if (current === undefined) options.unshift(Object.assign(new Option("Not planned yet", "-"), { disabled: true }));
  r.move.replaceChildren(...options);
  r.move.value = current ?? "-";
}

const topicTitle = (id) => snapshot.plan.topics.find((t) => t.id === id)?.title || id;

// Once both sides are merged in one integration branch, their conflict is behind us.
function handled(o) {
  const ids = [o.a, o.b].map((path) => snapshot.agents.find((x) => x.worktree?.path === path && !x.sharedCheckout)?.id);
  return snapshot.plan.topics.some((t) => ids.every((id) => linkOf(t.id).merged.includes(id)));
}

const conflictsOf = (path) => snapshot.overlaps.filter((o) => o.conflict && !handled(o) && (o.a === path || o.b === path)).map((o) => (o.a === path ? o.b : o.a));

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
  const b = el("button", "agent");
  b.append(el("span", "name", titleOf(a)));
  b.type = "button";
  b.dataset.agent = a.id;
  b.dataset.focus = `agent ${a.id}`;
  return b;
}

// Rebuilds a part only when its content changed, so focus and open folds survive.
function rebuild(node, content, build) {
  const key = JSON.stringify(content);
  if (node.dataset.key === key) return;
  node.dataset.key = key;
  const focus = node.contains(document.activeElement) && document.activeElement.dataset.focus;
  node.replaceChildren(...build());
  if (focus) node.querySelector(`[data-focus="${CSS.escape(focus)}"]`)?.focus();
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
  const hard = snapshot.overlaps.filter((o) => o.conflict && !handled(o));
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

function renderDecisions() {
  const list = $("needs").querySelector(".decisions");
  const view = snapshot.plan.decisions.map((d) => ({ ...d, chosen: asked({ decision: d.id })?.option || "" }));
  const able = canAct();
  rebuild(list, [view, able], () => view.map((d) => {
    const li = el("li", "decision");
    const options = el("div", "controls");
    options.append(...d.options.map((o) => {
      const b = button(o, `decide ${d.id} ${o}`, { kind: "decide", decision: d.id, option: o });
      b.setAttribute("aria-pressed", String(d.chosen === o));
      b.disabled = !able;
      return b;
    }));
    li.append(el("h3", "", d.title));
    if (d.detail) li.append(el("p", "", d.detail));
    li.append(options);
    if (d.chosen) li.append(el("p", "asked", `You chose “${d.chosen}”. The integrator is on it.`));
    return li;
  }));
  list.hidden = view.length === 0;
  return view.filter((d) => !d.chosen).length;
}

// What stands between a topic and its target, most urgent first.
function topicState(t, run) {
  const nodes = [];
  const say = (kind, text, at) => {
    const p = el("p", `state ${kind}`, text);
    if (at) p.append(" ", stamp(at, " ago"));
    nodes.push(p);
  };
  if (snapshot.controls.holds[t.id]) say("wait", "On hold: nothing is merged, tested or landed until you release it.");
  if (run.state === "merged") { say("good", `Landed on ${t.target}`); return nodes; }
  if (run.conflict) {
    const files = run.conflict.files;
    const other = snapshot.agents.find((a) => a.id === run.conflict.with);
    say("bad", `Resolving a conflict with ${other ? titleOf(other) : snapshot.plan.topics.some((x) => x.id === run.conflict.with) ? topicTitle(run.conflict.with) : run.conflict.with || "earlier work"} in ${files.slice(0, 3).join(", ")}${files.length > 3 ? ` and ${files.length - 3} more` : ""}`);
  }
  if (run.test) say(run.test.ok ? "good" : "bad", `Full tests ${run.test.ok ? "passed" : "failed"}`, run.test.at);
  return nodes;
}

function stamp(at, suffix) {
  const t = el("time", "");
  t.dateTime = at;
  t.title = new Date(at).toLocaleString();
  t.dataset.suffix = suffix;
  tickTime(t);
  return t;
}

function tickTime(t) {
  const text = ago(t.dateTime);
  setText(t, text === "just now" ? text : text + (t.dataset.suffix || ""));
}

function topicControls(t, run) {
  const box = el("div", "controls");
  if (run.pr?.startsWith("https://")) {
    const a = el("a", "open", "View pull request");
    a.href = run.pr;
    a.target = "_blank";
    a.rel = "noreferrer";
    a.dataset.focus = `pr ${t.id}`;
    box.append(a);
  }
  if (canAct() && run.state !== "merged") {
    const held = Boolean(snapshot.controls.holds[t.id]);
    const b = button(held ? "Release" : "Hold", `hold ${t.id}`, { kind: held ? "release" : "hold", topic: t.id });
    b.setAttribute("aria-label", `${held ? "Release" : "Hold"} ${t.title}`);
    const label = el("label", "check");
    const check = el("input");
    check.type = "checkbox";
    check.checked = Boolean(snapshot.controls.approveSplits[t.id]);
    check.dataset.focus = `splits ${t.id}`;
    check.addEventListener("change", async () => {
      if (!await act(check, { kind: "approve_splits", topic: t.id, on: check.checked })) check.checked = !check.checked;
    });
    label.append(check, "Ask me before splitting it");
    box.append(b, label);
  }
  return box;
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
  const view = topics.map((t) => [t.id, t.title, t.branch, t.target, t.after, t.why, t.people.map((a) => [a.id, titleOf(a)]),
    snapshot.runs[t.id], snapshot.links[t.id], snapshot.controls.holds[t.id], snapshot.controls.approveSplits[t.id], canAct()]);
  rebuild($("routes").querySelector(".topics"), view, () => topics.map((t) => {
    const box = el("article", "topic");
    const head = el("h3", "", t.title);
    const route = el("div", "route");
    const run = runOf(t.id);
    const landed = run.state === "merged";
    const { merged, synced } = linkOf(t.id);
    const branch = run.branch || t.branch;
    const from = el(branch && t.people.length > 1 ? "ol" : "ul", "from");
    from.setAttribute("aria-label", branch ? "Merged in this order" : "Work");
    from.append(...t.people.map((a) => { 
      const li = el("li");
      const done = landed || merged.includes(a.id);
      li.toggleAttribute("data-done", done);
      const b = agentButton(a);
      if (done) b.append(el("span", "tag", landed ? "landed" : synced.includes(a.id) ? "merged, up to date" : "merged"));
      li.append(b);
      return li;
    }));
    route.append(from);
    if (branch) {
      const stop = el("div", "stop", branch);
      stop.toggleAttribute("data-done", landed || merged.length > 0);
      route.append(stop);
    }
    const target = el("div", "stop target", t.target);
    target.toggleAttribute("data-done", landed);
    route.append(target);
    box.append(head, route, ...topicState(t, run));
    const first = !landed && t.after && runOf(t.after).state !== "merged" && topics.find((x) => x.id === t.after);
    const why = [first ? `Waits for “${first.title}” to land.` : "", t.why].filter(Boolean).join(" ");
    if (why) box.append(el("p", "note", why));
    const controls = topicControls(t, run);
    if (controls.childElementCount) box.append(controls);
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
  const questions = renderDecisions();
  const calls = groups.needs.length + questions;
  const what = questions ? (calls === 1 ? "decision needs" : "things need") : calls === 1 ? "agent needs" : "agents need";
  setText($("needs-title"), calls ? `${calls} ${what} you` : "Needs you");
  $("needs").querySelector(".empty").hidden = groups.needs.length + snapshot.plan.decisions.length > 0;
  setText($("working-title"), groups.working.length ? `Working (${groups.working.length})` : "Working");
  setText($("finished").querySelector("h2"), `Finished (${groups.finished.length})`);
  document.title = `${calls ? `(${calls}) ` : ""}${snapshot.repo.split("/").pop()} integrator`;
}

function renderHistory(history) {
  const shown = allHistory ? history : history.slice(0, SHORT_HISTORY);
  $("history").querySelector(".events").replaceChildren(...shown.map((e) => {
    const li = el("li");
    const time = stamp(e.at, "");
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
  for (const t of document.querySelectorAll("time")) tickTime(t);
  renderHealth();
}, 15000);
if (!document.hidden) connect();
