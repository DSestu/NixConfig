"use strict";
// Thread text is untrusted: it only ever reaches the page through textContent.

const $ = (id) => document.getElementById(id);

const STATUS = {
  preparing: "Setting up", queued: "Queued", starting: "Starting", running: "Working", waiting: "Waiting",
  idle: "Idle", completed: "Done", interrupted: "Interrupted", failed: "Failed", cancelled: "Cancelled", rolled_back: "Rolled back",
};
const BUSY = new Set(["preparing", "queued", "starting", "running", "waiting"]);
const REASON = { input: "Waiting for your answer", request: "Waiting for your approval", failed: "The run failed. Open it to retry or stop." };
const FILE = { A: "added", M: "modified", D: "deleted", R: "renamed", T: "type changed", C: "copied", U: "conflict", "?": "new" };
const LOOSE = "~loose"; // the column of agents without a topic; no topic id looks like this
const MIN = 60000, HOUR = 60 * MIN;

const repos = new Map(); // name -> { alive, snapshot, model }, in the order of the lanes
let snapshot = null; // of the open repo; within() lends it to another one
let shown = ""; // the open repo
let chosen = ""; // repo the user opened; "" follows whatever needs the user
let lost = false;
let source = null;
let toastTimer = 0;
let picked = null; // topic the user opened; null follows whatever needs the user
let open = null; // agent whose details are shown
let tie = null; // collision whose text is shown
let model = null;

const still = matchMedia("(prefers-reduced-motion: reduce)");
const width = () => document.body.clientWidth;
const narrow = () => width() <= 900;
const phone = () => width() <= 520;

// ---- talking to the server

const many = () => repos.size > 1;
const dead = () => repos.get(snapshot.repo)?.alive === false; // its program crashed
function within(name, work) {
  const keep = [snapshot, model];
  ({ snapshot, model } = repos.get(name));
  try { return work(); } finally { [snapshot, model] = keep; }
}
const lastPart = (name) => name.split("/").pop();
// Two owners can have a repo of the same name.
const nameOf = (name) => ([...repos.keys()].some((n) => n !== name && lastPart(n) === lastPart(name)) ? name : lastPart(name));

// Clicks are only useful while somebody can act on them.
const canAct = () => !lost && !dead() && snapshot.agents.some((a) => a.integrator && !a.settled);
const asked = (match) => snapshot.controls.requests.find((r) => Object.entries(match).every(([k, v]) => (Array.isArray(v) ? v.includes(r[k]) : r[k] === v)));
const unanswered = (decisions) => decisions.filter((d) => !asked({ decision: d.id }));
const runOf = (topic) => snapshot.runs[topic] || {};
const linkOf = (topic) => snapshot.links[topic] || { merged: [], synced: [] };

async function act(control, request) {
  const focus = document.activeElement === control && control.dataset.focus;
  control.disabled = true;
  try {
    const res = await fetch("api/action", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Integrator-Token": document.querySelector("meta[name=integrator-token]").content },
      body: JSON.stringify({ repo: snapshot.repo, ...request }),
    });
    if (!res.ok) throw new Error((await res.text()).trim());
    toast("");
    return true;
  } catch (err) {
    toast(err instanceof TypeError ? "The integrator did not answer, so nothing was changed." : err.message);
    return false;
  } finally {
    control.disabled = false;
    // A disabled control loses the focus, and a snapshot may have replaced it meanwhile.
    if (focus && document.activeElement === document.body) document.querySelector(`[data-focus="${CSS.escape(focus)}"]`)?.focus({ preventScroll: true });
  }
}

function toast(text) {
  clearTimeout(toastTimer);
  setText($("toast"), text);
  if (text) toastTimer = setTimeout(() => toast(""), 8000);
}

// ---- small helpers

function el(tag, className, ...children) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  for (const c of children) if (c !== undefined && c !== null && c !== false && c !== "") node.append(c);
  return node;
}

function svg(tag, attrs, parent) {
  const node = document.createElementNS("http://www.w3.org/2000/svg", tag);
  for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
  parent.append(node);
  return node;
}

function button(className, focus, click, ...children) {
  const b = el("button", className, ...children);
  b.type = "button";
  b.dataset.focus = focus;
  b.addEventListener("click", click);
  return b;
}

const send = (text, focus, request) => { const { repo } = snapshot, b = button("do", focus, () => act(b, { repo, ...request }), text); return b; };

function setText(node, text) {
  if (node.textContent !== text) node.textContent = text;
  node.hidden = text === "";
}

function link(text, href, focus) {
  const a = el("a", "do", text);
  a.href = href;
  a.target = "_blank";
  a.rel = "noreferrer";
  a.dataset.focus = focus;
  return a;
}

const plural = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;
const msOf = (when) => new Date(when || NaN).getTime();

function ago(when) {
  const s = Math.max(0, (Date.now() - msOf(when)) / 1000);
  if (!Number.isFinite(s)) return "";
  if (s < 60) return "now";
  if (s < 3600) return `${Math.floor(s / 60)} min`;
  if (s < 86400) return `${Math.floor(s / 3600)} h`;
  return plural(Math.floor(s / 86400), "day");
}

const hhmm = (when) => { const d = new Date(when); return `${d.getHours()}:${String(d.getMinutes()).padStart(2, "0")}`; };
// A clock time says nothing about last week.
const clock = (when) => (Date.now() - msOf(when) < 20 * HOUR ? hhmm(when) : ago(when));

// Text that depends on the time of day is refreshed in place, without a new snapshot.
const TICK = { ago, clock, waited: (at) => (ago(at) === "now" ? " waits for you" : ` has waited ${ago(at)} for you`), ran: (at) => ran(at) };
const ran = (at) => { const s = Math.max(0, Math.round((Date.now() - msOf(at)) / 1000)); return s < 90 ? `${s} s` : `${Math.floor(s / 60)} min`; };
function stamp(at, kind) {
  const t = el("time");
  t.dateTime = at || "";
  t.dataset.kind = kind;
  if (at) t.title = new Date(at).toLocaleString();
  t.textContent = at ? TICK[kind](at) : "";
  return t;
}
function tickTimes(root) {
  for (const t of root.querySelectorAll("time[data-kind]")) {
    const text = t.dateTime ? TICK[t.dataset.kind](t.dateTime) : "";
    if (t.textContent !== text) t.textContent = text;
  }
}

// Rebuilds a part only when its content changed. Focus, scroll and an open list survive.
function rebuild(node, content, build) {
  const key = JSON.stringify(content);
  if (node.dataset.key === key) return false;
  const active = node.contains(document.activeElement) ? document.activeElement : null;
  if (active?.tagName === "SELECT") return false; // tried again on blur and on the next snapshot
  node.dataset.key = key;
  const focus = active?.dataset.focus;
  const scrolled = new Map([...node.querySelectorAll("[data-scroll]")].map((n) => [n.dataset.scroll, n.scrollTop]));
  node.replaceChildren(...[build()].flat().filter(Boolean));
  for (const n of node.querySelectorAll("[data-scroll]")) n.scrollTop = scrolled.get(n.dataset.scroll) || 0;
  if (focus) node.querySelector(`[data-focus="${CSS.escape(focus)}"]`)?.focus({ preventScroll: true });
  return true;
}

// ---- what the snapshot means

const titleOf = (a) => a.title || a.worktree?.branch || a.worktree?.path.split("/").pop() || "Untitled";
const providerOf = (a) => (/claude/i.test(a.provider) ? "Claude" : /cursor/i.test(a.provider) ? "Cursor" : /codex/i.test(a.provider) ? "Codex" : a.provider || "");
// T3 knows of some questions; the others are only written at the end of a message.
const wants = (a) => a.needsYou || a.asks !== "";
const wish = (a) => (a.needsReason === "failed" ? REASON.failed : a.asks || REASON[a.needsReason] || "Needs you");
const topicTitle = (id) => snapshot.plan.topics.find((t) => t.id === id)?.title || id;
// A topic can come after one of another repo, written as owner/repo:topic.
const remote = (after) => after.includes(":");
const linked = (after) => snapshot.linked[after] || { repo: after.split(":")[0], topic: after.split(":")[1], title: after.split(":")[1], state: "" };
const afterTitle = (after) => (remote(after) ? `${linked(after).title} (${nameOf(linked(after).repo)})` : topicTitle(after));
const afterLanded = (after) => (remote(after) ? linked(after) : runOf(after)).state === "merged";
// An agent that works in two repos asks once, in the repo it is at home.
const askers = () => snapshot.agents.filter((a) => wants(a) && !(a.guest && [...repos.values()].some((r) => r.snapshot !== snapshot && r.snapshot.agents.some((x) => x.id === a.id && !x.guest))));
const questions = () => askers().length + unanswered(snapshot.plan.decisions).length;

function groupOf(a) {
  if (wants(a)) return "needs";
  if (BUSY.has(a.status)) return "working";
  const own = a.worktree && !a.sharedCheckout;
  if (own && !a.settled && (a.worktree.files.length > 0 || a.worktree.ahead > 0 || a.worktree.error)) return "paused";
  return "finished";
}

// Once both sides are merged in one integration branch, their conflict is behind us.
function handled(o) {
  const ids = [o.a, o.b].map((path) => snapshot.agents.find((x) => x.worktree?.path === path && !x.sharedCheckout)?.id);
  return snapshot.plan.topics.some((t) => ids.every((id) => linkOf(t.id).merged.includes(id)));
}

const overlapsOf = (a, conflict) => (a.sharedCheckout || !a.worktree ? [] : snapshot.overlaps.filter((o) => o.conflict === conflict && !(conflict && handled(o)) && (o.a === a.worktree.path || o.b === a.worktree.path)));
const otherSide = (o, a) => (o.a === a.worktree.path ? o.b : o.a);
const agentAt = (path) => snapshot.agents.find((x) => x.worktree?.path === path && !x.sharedCheckout);

function nameOfTree(path) {
  if (path === snapshot.root) return "the main checkout";
  const a = agentAt(path);
  return a ? titleOf(a) : path.split("/").pop();
}

// A mark left behind by a killed run must not count forever.
const testing = (run) => (run.testing && run.state !== "merged" && Date.now() - msOf(run.testing) < 3 * HOUR ? run.testing : null);
function testShare(run) {
  const usual = run.test?.seconds || Math.max(0, ...Object.values(snapshot.runs).map((r) => r.test?.seconds || 0));
  return [usual, usual ? Math.min(0.94, Math.max(0, Date.now() - msOf(run.testing)) / 1000 / usual) : 0.5];
}

const hues = new Map();
function hueOf(topic, live) {
  const key = (x) => `${snapshot.repo} ${x}`, id = key(topic);
  if (!hues.has(id)) {
    const used = new Set(live.map((x) => hues.get(key(x))));
    hues.set(id, [1, 2, 3, 4, 5].find((h) => !used.has(h)) || (hues.size % 5) + 1);
  }
  return hues.get(id);
}

const eventAt = (match) => snapshot.history.find((e) => match(e))?.at;

function eventsOf(t, members) {
  const list = [];
  for (const e of snapshot.history) {
    if (e.topic !== t.id && !members.some((a) => a.id === e.agentId)) continue;
    const say = {
      merged: e.agentId && [e.title, "joined"], merge_conflict: ["Conflict", "being resolved"],
      testing: ["Tests", "started"], tested: ["Tests", /fail/i.test(e.text) ? "failed" : "passed"],
      pr: ["Pull request", "opened"], landed: ["Landed", `on ${t.target}`],
      needs_you: [e.title, e.text.toLowerCase()], status: [e.title, e.text.toLowerCase()],
    }[e.kind];
    if (say && !(e.kind === "merged" && list.some((x) => x.joined && x.agent === e.agentId))) list.push({ at: e.at, who: say[0], text: say[1], agent: e.agentId, joined: e.kind === "merged" });
  }
  for (const a of members) if (a.startedAt) list.push({ at: a.startedAt, who: titleOf(a), text: "started", agent: a.id });
  return list;
}

function buildModel() {
  const byId = new Map(snapshot.agents.map((a) => [a.id, a]));
  const live = snapshot.plan.topics.map((t) => t.id);
  const order = { you: 0, work: 1, idle: 2 };
  const mood = (a) => ({ needs: "you", working: "work" })[groupOf(a)] || "idle";
  const cardOf = (a) => ({ a, mood: mood(a) });
  const topics = [];
  for (const t of snapshot.plan.topics) {
    const run = runOf(t.id);
    const members = t.members.map((id) => byId.get(id)).filter((a) => a && !a.settled);
    if (!members.length) continue;
    const landed = run.state === "merged";
    const joined = members.filter((a) => landed || linkOf(t.id).merged.includes(a.id));
    // An agent that goes on after its work was merged is both: joined, and at work.
    const cards = members.map(cardOf).filter((c) => c.mood === "you" || c.mood === "work" || !joined.includes(c.a)).sort((x, y) => order[x.mood] - order[y.mood]);
    const tests = testing(run);
    const stage = landed ? 4 : run.pr ? 3 : tests ? 1 : run.test?.ok ? 2 : 0;
    const events = eventsOf(t, members);
    for (const a of joined) if (!events.some((e) => e.joined && e.agent === a.id)) events.push({ at: landed ? run.landedAt : "", who: titleOf(a), text: "joined", agent: a.id, joined: true });
    events.sort((x, y) => (y.at || "").localeCompare(x.at || ""));
    let rest = 9 - joined.length;
    const { holds } = snapshot.controls;
    topics.push({
      ...t, run, members, joined, cards: pairUp(cards), stage, tests, landed, held: Boolean(holds[t.id]) && !landed, hue: hueOf(t.id, live),
      events: events.filter((e) => e.joined || rest-- > 0), decisions: snapshot.plan.decisions.filter((d) => d.topic === t.id),
      first: !landed && t.after && !afterLanded(t.after) ? afterTitle(t.after) : "",
    });
  }
  const placed = new Set(topics.flatMap((t) => t.members.map((a) => a.id)));
  const rest = snapshot.agents.filter((a) => !placed.has(a.id) && (!a.integrator || wants(a)));
  // Busy agents refresh constantly; ordering them by age would make cards jump.
  const loose = rest.filter((a) => groupOf(a) !== "finished").sort((x, y) => titleOf(x).localeCompare(titleOf(y))).map(cardOf).sort((x, y) => order[x.mood] - order[y.mood]);
  const columns = [...topics];
  if (loose.length) {
    const planner = snapshot.agents.some((a) => a.integrator && !a.settled);
    columns.push({
      id: LOOSE, loose: true, hue: 0, title: topics.length ? "No topic yet" : "Agents", target: "", members: loose.map((c) => c.a), joined: [], cards: pairUp(loose), events: [], decisions: [], run: {}, stage: 0,
      why: planner ? "The integrator gives them a topic once it knows what they change." : "No integrator is planning topics for this repo.",
    });
  }
  return {
    columns, topics, loose,
    finished: rest.filter((a) => groupOf(a) === "finished" && !a.integrator && (a.settled || !a.threadId)).sort((x, y) => (y.updatedAt || "").localeCompare(x.updatedAt || "")),
    // Stopped, not settled and without a question, also when its card is in a column.
    done: snapshot.agents.filter((a) => a.threadId && !a.integrator && !a.settled && !wants(a) && !BUSY.has(a.status)).sort((x, y) => (y.updatedAt || "").localeCompare(x.updatedAt || "")),
  };
}

// Puts agents that collide next to each other, so one mark between them says it all.
function pairUp(cards) {
  const out = [];
  const left = [...cards];
  while (left.length) {
    const c = left.shift();
    out.push(c);
    for (const o of overlapsOf(c.a, true)) {
      const i = left.findIndex((x) => !x.a.sharedCheckout && x.a.worktree?.path === otherSide(o, c.a));
      if (i >= 0) { left.unshift(...left.splice(i, 1)); break; }
    }
  }
  return out;
}

function current() {
  const { columns } = model;
  const has = (test) => columns.find(test)?.id;
  if (columns.some((t) => t.id === picked)) return picked;
  return has((t) => t.cards.some((c) => c.mood === "you") || unanswered(t.decisions).length) ?? has((t) => t.cards.some((c) => overlapsOf(c.a, true).length)) ?? has((t) => t.id === snapshot.glance.now.doing?.topic) ?? has((t) => t.cards.some((c) => c.mood === "work")) ?? columns[0]?.id;
}

// How much a repo deserves to be the open one.
function urgency() {
  const cards = model.columns.flatMap((t) => t.cards);
  if (questions()) return 4;
  if (cards.some((c) => overlapsOf(c.a, true).length)) return 3;
  if (snapshot.glance.now.kind === "command") return 2;
  return cards.some((c) => c.mood === "work") ? 1 : 0;
}

function openRepo() {
  if (repos.has(chosen)) return chosen;
  // Nothing moves away under the pointer or the focus, nor for a tie.
  if (repos.has(shown) && $("open").matches(":hover, :focus-within")) return shown;
  const names = [...repos.keys()], score = new Map(names.map((n) => [n, within(n, urgency)])), best = Math.max(...score.values());
  return score.get(shown) === best ? shown : names.find((n) => score.get(n) === best);
}

const chosenOf = (t) => t.members.find((a) => a.id === open) || t.cards[0]?.a || t.members[0];

// ---- pieces

const stateOf = (a) => (a.threadId ? STATUS[a.status] || a.status || "Unknown" : "No thread found");

function doing(a) {
  const who = providerOf(a);
  if (wants(a)) return [wish(a)];
  if (a.status === "running" && a.activity) return [who, a.activity];
  const facts = !BUSY.has(a.status) && a.worktree && !a.sharedCheckout && (a.worktree.error ? "could not read its worktree" : a.worktree.files.length ? `${plural(a.worktree.files.length, "file")} changed` : "");
  return [who, stateOf(a).toLowerCase(), facts];
}

const waitingSince = (a) => eventAt((e) => e.kind === "needs_you" && e.agentId === a.id) || a.updatedAt;
const t3Link = (a) => a.link.startsWith("https://") && a.link;

function answer(a) {
  if (!t3Link(a)) return null;
  const go = link(a.needsReason === "failed" ? "Open in T3" : "Answer in T3", a.link, `answer ${a.id}`);
  go.classList.add("main");
  go.setAttribute("aria-label", `${go.textContent}: ${titleOf(a)}`);
  return go;
}

function card(c, t, mode) {
  const { a, mood } = c;
  const beside = mode === "wide" && !narrow(); // details have their own place
  const shown = beside ? chosenOf(t)?.id === a.id : open === a.id && mode !== "slim";
  const li = el("li", `strand ${mood}`);
  li.dataset.agent = a.id;
  li.dataset.flip = `agent ${a.id}`;
  li.classList.toggle("sel", beside && shown);
  const head = button("", `agent ${a.id}`, () => {
    if (mode === "slim") { choose(t.id, a.id); return; }
    open = open === a.id && !beside ? null : a.id;
    render();
  }, el("b", "", titleOf(a)), el("span", "", doing(a).filter(Boolean).join(", ")), stamp(mood === "you" ? waitingSince(a) : a.updatedAt, "ago"));
  head.setAttribute("aria-expanded", String(shown));
  li.append(head);
  if (shown && !beside) li.append(about(a));
  else if (mood === "you" && !shown && mode !== "slim") { const go = answer(a); if (go) li.append(go); }
  return li;
}

const base = (path) => path.split("/").pop();
const fileList = (files) => (files.length > 5 ? `${files.slice(0, 5).join(", ")} and ${files.length - 5} more` : files.join(", "));

function clash(o, a, next) {
  const id = [o.a, o.b].join(" ");
  const li = el("li", next ? "clash" : "clash end");
  li.dataset.flip = `clash ${id}`;
  const b = button("", `clash ${id} ${a.id}`, (e) => { e.stopPropagation(); tie = tie === id ? null : id; render(); }, base(o.files[0]) + (o.files.length > 1 ? ` +${o.files.length - 1}` : ""));
  b.setAttribute("aria-expanded", String(tie === id));
  const other = nameOfTree(otherSide(o, a));
  b.setAttribute("aria-label", `Conflict in ${plural(o.files.length, "file")}: ${titleOf(a)} and ${other}`);
  li.append(b, el("span", "", next ? "Both change it" : `with ${other}`));
  if (tie === id) li.append(el("div", "tie", el("b", "", "The same lines change in both"), `${fileList(o.files)}. Git cannot merge ${titleOf(a)} and ${other} by itself.`));
  return li;
}

// Cards with the collisions between them. One pair of neighbours gets one mark.
function strands(t, mode, list) {
  const out = [];
  const told = new Set();
  list.forEach((c, i) => {
    out.push(card(c, t, mode));
    for (const o of overlapsOf(c.a, true)) {
      const id = `${o.a} ${o.b}`;
      if (told.has(id)) continue;
      const next = list[i + 1] && otherSide(o, c.a) === list[i + 1].a.worktree?.path && !list[i + 1].a.sharedCheckout;
      if (!next && list.slice(i + 1).some((x) => x.a.worktree?.path === otherSide(o, c.a) && !x.a.sharedCheckout)) continue; // told there
      told.add(id);
      out.push(clash(o, c.a, next));
    }
  });
  return out;
}

// A click is a message to the integrator thread, which reads it between two turns.
const uptake = () => (snapshot.agents.some((a) => a.integrator && BUSY.has(a.status)) ? "Sent to the integrator, which is working now." : "Sent to the integrator, which starts in a few seconds.");

function choice(d) {
  const chosen = asked({ decision: d.id })?.option || "";
  const box = el("li", "choice", el("div", "", el("b", "", d.title), many() && el("div", "from", nameOf(snapshot.repo)), d.detail, chosen && el("div", "", `You chose “${chosen}”. ${uptake()}`)));
  box.classList.toggle("answered", Boolean(chosen));
  box.dataset.flip = `choice ${snapshot.repo} ${d.id}`;
  box.append(el("div", "acts", ...d.options.map((o, i) => {
    const b = send(o, `decide ${snapshot.repo} ${d.id} ${o}`, { kind: "decide", decision: d.id, option: o });
    if (i === 0 && !chosen) b.classList.add("main");
    b.setAttribute("aria-pressed", String(chosen === o));
    b.disabled = !canAct();
    return b;
  })));
  return box;
}

const agentView = (a) => [a.id, a.title, a.status, a.needsYou, a.needsReason, a.asks, a.activity, a.lastMessage, a.updatedAt, a.link, a.provider, a.model, a.settled, a.sharedCheckout, a.worktree && [a.worktree.path, a.worktree.branch, a.worktree.detached, a.worktree.ahead, a.worktree.behind, a.worktree.error, a.worktree.files], overlapsOf(a, true), overlapsOf(a, false)];
const aboutView = (a) => [agentView(a), snapshot.plan.summaries[a.id], snapshot.plan.subagents.filter((s) => s.parentId === a.id), snapshot.plan.topics.map((t) => [t.id, t.title, t.members.includes(a.id), runOf(t.id).state]), snapshot.controls.requests.filter((r) => r.agent === a.id), canAct()];

function about(a) {
  const box = el("div", "about");
  fillAbout(box, a, true);
  return box;
}

function fillAbout(box, a, inline) {
  const w = a.sharedCheckout ? null : a.worktree;
  const add = (...nodes) => box.append(...nodes.filter(Boolean));
  const hot = new Set(overlapsOf(a, true).flatMap((o) => o.files));
  if (!inline) {
    add(el("h3", "", titleOf(a)), wants(a) ? el("p", "dim", providerOf(a), stamp(waitingSince(a), "waited")) : el("p", "dim", [providerOf(a), stateOf(a).toLowerCase()].filter(Boolean).join(", ")));
  }
  if (wants(a)) add(inline ? answer(a) : el("div", "answer", el("b", "", wish(a)), answer(a)));
  const summary = snapshot.plan.summaries[a.id];
  if (summary) {
    // A summary is written now and then; say so when it is old.
    const p = el("p", "", summary.text);
    if (Date.now() - msOf(summary.at) > 30 * MIN) p.append(el("span", "dim", " (", stamp(summary.at, "ago"), " ago)"));
    add(p);
  }
  if (a.lastMessage) {
    const p = el("p", "message", a.lastMessage);
    p.dataset.scroll = `message ${a.id}`;
    p.tabIndex = 0; // it scrolls, so the keyboard must reach it
    p.setAttribute("aria-label", "Last message");
    p.setAttribute("role", "group");
    add(p);
  }
  for (const o of overlapsOf(a, true)) add(el("div", "bump", el("b", "", `Conflict with ${nameOfTree(otherSide(o, a))}`), `The same lines change in ${fileList(o.files)}.`));
  for (const o of overlapsOf(a, false)) add(el("p", "dim", `Also changes ${fileList(o.files)}, like ${nameOfTree(otherSide(o, a))}. That merges cleanly.`));
  const helpers = snapshot.plan.subagents.filter((s) => s.parentId === a.id);
  if (helpers.length) add(el("div", "", el("h4", "", "Subagents"), el("ul", "", ...helpers.map((s) => el("li", "", s.title + (s.status ? `, ${(STATUS[s.status] || s.status).toLowerCase()}` : ""))))));
  if (w?.files.length) {
    const list = el("ul", "files", ...w.files.map((f) => el("li", "", el("div", hot.has(f.path) ? "hot" : "", f.path), el("span", "", (FILE[f.status] || f.status) + (f.uncommitted ? ", not committed" : "")))));
    list.dataset.scroll = `files ${a.id}`;
    list.tabIndex = 0;
    list.setAttribute("aria-label", "Changed files");
    add(el("div", "", el("h4", "", plural(w.files.length, "file")), list));
  }
  if (a.worktree) {
    const facts = [a.sharedCheckout ? "Main checkout, shared" : w.detached ? "No branch" : w.branch, w?.ahead && `${w.ahead} ahead`, w?.behind && `${w.behind} behind`].filter(Boolean).join(", ");
    add(el("div", "dim", facts, el("div", "path", a.worktree.path), a.worktree.error && `Git said: ${a.worktree.error}`));
  }
  if (a.model) add(el("p", "dim", a.model));

  const pausing = asked({ agent: a.id, kind: ["pause", "resume"] });
  const moving = asked({ agent: a.id, kind: "move" });
  if (pausing || moving) {
    add(el("p", "", [pausing && `You asked to ${pausing.kind} this agent.`, moving && (moving.topic ? `You moved it to “${topicTitle(moving.topic)}”.` : "You gave it a topic of its own."), uptake()].filter(Boolean).join(" ")));
  }
  const acts = el("div", "acts");
  if (t3Link(a) && !wants(a)) acts.append(link("Open in T3", a.link, `open ${a.id}`));
  if (canAct() && w && !a.integrator) {
    const kind = groupOf(a) === "working" ? "pause" : a.status === "interrupted" ? "resume" : "";
    if (kind && pausing?.kind !== kind) acts.append(send(kind === "pause" ? "Pause" : "Resume", `pause ${a.id}`, { kind, agent: a.id }));
    if (snapshot.plan.topics.length) acts.append(moveList(a, moving));
  }
  if (acts.childElementCount) add(acts);
}

function moveList(a, moving) {
  const { topics } = snapshot.plan;
  const now = moving ? moving.topic || "" : topics.find((t) => t.members.includes(a.id))?.id;
  const options = [...topics.filter((t) => runOf(t.id).state !== "merged" || t.id === now).map((t) => new Option(t.title, t.id)), new Option("A topic of its own", "")];
  if (now === undefined) options.unshift(Object.assign(new Option("Not planned yet", "-"), { disabled: true }));
  const select = el("select", "", ...options);
  select.value = now ?? "-";
  select.dataset.focus = `move ${a.id}`;
  select.addEventListener("change", async () => {
    if (!await act(select, { kind: "move", agent: a.id, topic: select.value })) select.value = now ?? "-";
  });
  select.addEventListener("blur", () => render());
  return el("label", "", "Topic", select);
}

// ---- columns

const cols = new Map(); // topic id -> its column, kept so that focus and motion survive updates

function createColumn(id) {
  const c = { node: el("section", "col"), svg: null, rows: {} };
  c.svg = svg("svg", { "aria-hidden": "true" }, c.node);
  for (const [name, tag, cls] of [["head", "header", "head"], ["target", "div", "step target"], ["pr", "div", "step"], ["tests", "div", "step"], ["now", "div", "nowrow"], ["body", "ol", "body"], ["about", "aside", "about"]]) {
    c.rows[name] = el(tag, cls);
    c.node.append(c.rows[name]);
  }
  c.node.dataset.flip = `col ${id}`;
  // The whole narrow column is a target; its title is the real button.
  c.node.addEventListener("click", (e) => { if (c.mode === "slim" && !e.target.closest("button, a")) choose(id); });
  return c;
}

function updateColumn(c, t, mode) {
  const slim = mode === "slim", rail = mode === "rail", { rows } = c;
  c.mode = mode;
  c.topic = t;
  c.node.className = `col ${mode}${t.loose ? " lo" : ""}${c.roomy ? " roomy" : ""}`;
  c.node.style.setProperty("--hue", `var(--h${t.hue})`);
  c.node.setAttribute("aria-label", t.title);

  const able = canAct();
  rebuild(rows.head, [mode, t.title, t.why, t.first, t.held, able, snapshot.controls.approveSplits[t.id], t.landed, t.run.pr], () => {
    if (rail) return [];
    if (slim) return [el("h2", "", button("", `topic ${t.id}`, () => choose(t.id), t.title))];
    return [el("h2", "", t.title), el("p", "", [t.first && `Waits for “${t.first}” to land.`, t.why].filter(Boolean).join(" ")), topicControls(t, able)];
  });

  const step = (node, name, text, on, bad) => {
    node.classList.toggle("on", Boolean(on));
    node.classList.toggle("bad", Boolean(bad));
    rebuild(node, [mode, name, text.map((x) => (x instanceof Node ? x.dataset.kind + x.dateTime + x.href : x))], () => (rail || !name ? [] : [el("b", "", name), el("span", "", ...text)]));
  };
  const { run } = t, all = t.members.length;
  if (t.loose) {
    for (const n of [rows.target, rows.pr]) step(n, "", []);
    step(rows.tests, slim || rail ? "" : "Nothing to land yet", []);
  } else {
    step(rows.target, t.target, t.landed ? ["landed ", run.landedAt && stamp(run.landedAt, "clock")] : t.held ? [slim ? "held" : "you hold it"] : [slim ? "" : t.first ? "after the other topic" : "when the PR is merged"], t.landed || t.held);
    const number = /\/pull\/(\d+)/.exec(run.pr || "")?.[1];
    const pr = run.pr?.startsWith("https://") && Object.assign(el("a", "", number ? `#${number}` : "open"), { href: run.pr, target: "_blank", rel: "noreferrer" });
    if (pr) pr.dataset.focus = `pr ${t.id}`;
    step(rows.pr, slim ? "PR" : "Pull request", pr ? [pr, t.landed ? ", merged" : slim ? "" : ", open"] : [slim ? "" : "not open yet"], pr);
    const usual = t.tests && testShare(run)[0];
    const waits = t.joined.length < all ? (slim ? "" : all === 1 ? "when it is in" : `when all ${all} are in`) : slim ? "" : "next";
    step(rows.tests, "Tests", t.tests ? [stamp(t.tests, "ran"), usual && !slim ? ` of about ${usual} s` : ""] : run.test ? [run.test.ok ? "passed " : "failed ", ...(slim ? [] : [stamp(run.test.at, "clock")])] : [waits], t.stage > 0 || run.test, run.test && !run.test.ok && !t.tests);
  }
  rebuild(rows.now, [mode, hhmm(Date.now())], () => el("span", "", `Now, ${hhmm(Date.now())}`));

  const inline = !rail && !slim && narrow() && t.members.find((a) => a.id === open);
  rebuild(rows.body, [mode, narrow(), t.cards.map((x) => agentView(x.a)), unanswered(t.decisions).length, able, t.events, t.tests, run.conflict, tie, mode === "wide" && !narrow() ? chosenOf(t)?.id : open, inline && aboutView(inline)], () => {
    if (rail) {
      const b = button("", `topic ${t.id}`, () => choose(t.id), el("b", "", t.title));
      const calls = t.cards.filter((x) => x.mood === "you").length;
      b.setAttribute("aria-label", `${t.title}, ${plural(t.cards.length, "agent")}${calls ? `, ${calls} waiting for you` : ""}`);
      b.style.paddingTop = `${(t.loose ? 22 : 46) + Math.min(6, t.cards.length) * 15}px`;
      return [el("li", "", b)];
    }
    return bodyOf(t, mode);
  });
  const beside = mode === "wide" && !narrow() && chosenOf(t);
  rows.about.hidden = !beside;
  if (beside) rebuild(rows.about, aboutView(beside), () => { const box = el("div"); fillAbout(box, beside, false); return [...box.childNodes]; });
}

function bodyOf(t, mode) {
  const slim = mode === "slim", out = [];
  if (t.run.conflict) {
    const { files, with: w } = t.run.conflict;
    const other = snapshot.agents.find((a) => a.id === w);
    out.push(el("li", "bump", el("b", "", "Resolving a conflict"), slim ? "" : `With ${other ? titleOf(other) : topicTitle(w) || "earlier work"}, in ${fileList(files)}`));
  }
  if (unanswered(t.decisions).length) out.push(el("li", "choice", el("div", "", el("b", "", plural(unanswered(t.decisions).length, "choice")))));
  const cards = slim ? t.cards.slice(0, 4) : t.cards;
  out.push(...strands(t, mode, cards));
  if (cards.length < t.cards.length) out.push(el("li", "quiet", `and ${t.cards.length - cards.length} more`));
  if (!t.cards.length) out.push(el("li", "quiet", t.landed ? "Everything has landed." : t.tests ? "No agent is working. Tests are running." : "No agent is working on this."));
  for (const e of t.events) {
    if (slim && !e.joined) continue;
    const agent = t.members.find((a) => a.id === e.agent);
    const name = agent && !slim ? button("", `past ${e.at} ${e.agent} ${e.text}`, () => { open = narrow() && open === agent.id ? null : agent.id; render(); }, e.who) : el("b", "", e.who);
    const li = el("li", e.joined ? "past joined" : "past", el("div", "", name, ` ${e.text}`), stamp(e.at, "clock"));
    li.dataset.flip = `past ${t.id} ${e.at} ${e.agent} ${e.text}`;
    out.push(li);
    // A joined agent has no card, so on a small screen its details open here.
    if (agent && e.joined && narrow() && !slim && open === agent.id && !t.cards.some((c) => c.a.id === open)) out.push(el("li", "strand idle", about(agent)));
  }
  return out;
}

function topicControls(t, able) {
  if (t.loose || t.landed || !able) return null;
  const hold = send(t.held ? "Release" : "Hold", `hold ${t.id}`, { kind: t.held ? "release" : "hold", topic: t.id });
  hold.title = t.held ? "" : "Nothing is merged, tested or landed until you release it";
  hold.setAttribute("aria-label", `${t.held ? "Release" : "Hold"} ${t.title}`);
  const check = el("input");
  check.type = "checkbox";
  check.checked = Boolean(snapshot.controls.approveSplits[t.id]);
  check.dataset.focus = `splits ${t.id}`;
  check.addEventListener("change", async () => {
    if (!await act(check, { kind: "approve_splits", topic: t.id, on: check.checked })) check.checked = !check.checked;
  });
  return el("div", "acts", hold, el("label", "", check, "Ask me before splitting it"));
}

function renderColumns() {
  const box = $("cols"), sel = current(), { columns } = model;
  // Narrow columns keep their text only while all of them fit.
  const tight = narrow() || 500 + 182 * (columns.length - 1) > width() - 48;
  box.hidden = columns.length === 0;
  const seen = new Set(columns.map((t) => t.id));
  for (const [id, c] of cols) if (!seen.has(id)) { c.node.remove(); cols.delete(id); }
  columns.forEach((t, i) => {
    if (!cols.has(t.id)) cols.set(t.id, createColumn(t.id));
    const c = cols.get(t.id);
    // Moving a node drops its focus, so only what is out of place moves.
    if (box.children[i] !== c.node) box.insertBefore(c.node, box.children[i] || null);
    const mode = t.id === sel ? "wide" : tight ? "rail" : "slim";
    // Room for the integrator beside the branch, but not at the cost of the text.
    c.roomy = !t.loose && mode === "wide" && !narrow() && width() - 48 - (tight ? 54 : 182) * (columns.length - 1) >= 860;
    updateColumn(c, t, mode);
  });
  box.style.gridTemplateColumns = columns.map((t) => (t.id === sel ? `minmax(${narrow() ? phone() ? Math.max(224, Math.min(270, width() - 16 - 37 * (columns.length - 1))) : 270 : 500}px, 1fr)` : phone() ? "32px" : tight ? "44px" : "172px")).join(" ");
}

// ---- drawing: every line is work on its way to main

const mix = (a, share, b) => `color-mix(in oklab, ${a} ${share}%, ${b})`;
const thick = (n, k) => Math.min(22, Math.max(5, 3 + n * 2.1)) * k;
const size = (a) => a.worktree?.files.length || 1;
// An outline is a line in the topic's colour with the background drawn inside it.
function outline(g, d, w, hue, bg) {
  svg("path", { d, fill: "none", stroke: mix(hue, 62, bg), "stroke-width": w }, g);
  svg("path", { d, fill: "none", stroke: bg, "stroke-width": Math.max(1.5, w - 2.6) }, g);
}
const solid = (g, d, w, color) => svg("path", { d, fill: "none", stroke: color, "stroke-width": w }, g);
const PERIOD = 1600;
function moving(g, d, w, color) {
  const p = svg("path", { d, fill: "none", stroke: color, "stroke-width": w, "stroke-dasharray": "5 19", "stroke-linecap": "round", class: "moving" }, g);
  p.style.animationDelay = `${-(performance.now() % PERIOD)}ms`; // a redraw does not restart it
}

function drawColumn(c) {
  const { node, topic: t, mode, rows } = c, rail = mode === "rail", out = c.svg;
  out.replaceChildren();
  const o = node.getBoundingClientRect(), W = o.width;
  const at = (n) => { const r = n.getBoundingClientRect(); return { x: r.left - o.left, y: r.top - o.top, h: r.height, mid: (r.top + r.bottom) / 2 - o.top }; };
  const hue = `var(--h${t.hue})`, bg = "var(--bg)", w = 11, x0 = rail ? W / 2 : c.roomy ? 72 : 15;
  const yMain = at(rows.target).y + 7, yPr = at(rows.pr).y + 23, yTests = at(rows.tests).y + 23, yNow = at(rows.now).mid;
  const ahead = mode === "wide" && !narrow() ? at(rows.about).x : W;
  svg("rect", { x: 0, y: yMain, width: ahead, height: yNow - yMain, fill: mix("var(--ink)", 5, bg) }, out);
  const cards = rail ? t.cards.slice(0, 6) : [...rows.body.querySelectorAll(":scope > .strand[data-agent]")].map((n) => ({ ...t.cards.find((x) => x.a.id === n.dataset.agent), n }));

  if (!t.loose) {
    const pasts = rail ? [] : [...rows.body.querySelectorAll(":scope > .past")].map((n) => ({ y: at(n).y + 15, joined: n.classList.contains("joined") }));
    const lastJoined = pasts.filter((p) => p.joined).at(-1);
    const from = rail ? yNow + 26 : lastJoined?.y ?? yNow; // where work entered the branch
    const solidFrom = t.joined.length > 0;
    const [, share] = t.tests ? testShare(t.run) : [];
    const top = t.stage === 4 ? yMain : t.stage === 3 ? yPr - (t.held ? 21 : 12) : t.stage === 2 ? yTests : t.stage === 1 ? yNow - (yNow - yTests) * share : yNow;
    const step = c.roomy ? Math.min(18, 64 / cards.length) : Math.min(12, 30 / cards.length);
    if (!rail) cards.forEach((card, i) => {
      const r = at(card.n.firstElementChild), y = r.y + Math.min(25, r.h / 2), x = x0 + (cards.length - i) * step, ww = Math.min(7, thick(size(card.a), 0.6)), turn = Math.max(0, Math.min(10, r.x - x));
      const d = `M${r.x + 3} ${y}H${x + turn}Q${x} ${y} ${x} ${y - turn}V${yNow - 6}C${x} ${yNow - 26} ${x0} ${yNow - 10} ${x0} ${yNow - 34}`;
      const g = svg("g", { "data-line": card.a.id }, out);
      outline(g, d, ww, card.mood === "you" ? "var(--you)" : hue, bg);
      if (card.mood === "work" && card.a.status !== "waiting" && card.a.status !== "queued") moving(g, d, 2.5, hue);
    });
    if (pasts.length) solid(out, `M${x0} ${pasts.at(-1).y}V${Math.min(from, pasts[0].y)}`, 2.5, mix(hue, 45, bg));
    outline(out, `M${x0} ${from}V${yMain}`, w, hue, bg);
    c.fill = null;
    if (solidFrom) {
      c.fill = svg("rect", { x: x0 - w / 2, y: top, width: w, height: Math.max(0, from - top), fill: hue, class: "fill" }, out);
      if (t.tests) moving(out, `M${x0} ${from}V${top + 4}`, 3, mix("var(--on-hue)", 45, hue));
    }
    c.risen = { above: yNow - top, below: from - yNow, stage: t.stage };
    const failed = t.run.test && !t.run.test.ok && !t.tests;
    c.dots = [[yPr, t.stage >= 3], [yTests, t.stage >= 2, failed]].map(([y, on, bad]) => svg("circle", { cx: x0, cy: y, r: w / 2 + 3, fill: bad ? "var(--clash)" : on ? hue : bg, stroke: on || bad ? bg : hue, "stroke-width": 3 }, out));
    if (t.held) solid(out, `M${x0 - w / 2 - 5} ${yPr - 22}H${x0 + w / 2 + 5}`, 6, "var(--you)");
    pasts.forEach((p) => svg("circle", { cx: x0, cy: p.y, r: p.joined ? w / 2 + 3.5 : w / 2, fill: p.joined ? hue : bg, stroke: p.joined ? bg : mix(hue, 60, bg), "stroke-width": p.joined ? 3 : 2.5 }, out));
  }
  if (rail) cards.forEach((x, i) => svg("circle", { cx: W / 2, cy: yNow + (t.loose ? 22 : 46) + i * 15, r: 5.5, fill: x.mood === "you" ? "var(--you)" : x.mood === "work" ? mix(hue, 40, bg) : bg, stroke: x.mood === "you" ? "var(--you)" : hue, "stroke-width": 2.5 }, out));
  // Main and now run on over the gaps between the columns.
  const gap = phone() ? 3.5 : 6;
  solid(out, `M${-gap} ${yMain}H${W + gap}`, 10, "var(--ink)");
  solid(out, `M${-gap} ${yNow}H${W + gap}`, 2, "var(--ink)");
  c.mainAt = yMain;
  c.at = { x: x0, main: yMain, tests: yTests, now: yNow };
}

const STEPS = [10, 15, 30, 60, 120, 180, 240, 360].map((m) => m * MIN);

const LANE = 4; // topics a lane shows, so that one busy repo does not push the others away

// What the map shows of one repo. Called within() it.
function laneOf(name) {
  const { topics, loose } = model, now = Date.now();
  const landed = Object.values(snapshot.runs).filter((r) => r.landedAt && now - msOf(r.landedAt) < 14 * HOUR).sort((a, b) => a.landedAt.localeCompare(b.landedAt));
  const calls = (t) => t.cards.filter((c) => c.mood === "you").length + unanswered(t.decisions).length;
  const note = (t) => (calls(t) ? "needs you" : t.landed ? "landed" : t.held ? "held by you" : t.tests ? "testing" : t.first && remote(t.after) ? `waits for ${nameOf(linked(t.after).repo)}` : t.run.pr ? "PR open" : t.members.length > 1 ? `${t.joined.length} of ${t.members.length} in` : "");
  let rows = [
    ...topics.map((t) => ({ t, id: t.id, title: t.title, note: note(t), hue: t.hue, you: calls(t) > 0, busy: t.cards.some((c) => c.mood === "work") || t.tests, after: t.first && remote(t.after) ? t.after : "" })),
    ...loose.filter((c) => c.mood !== "idle").slice(0, 3).map((c) => ({ c, id: LOOSE, agent: c.a.id, title: titleOf(c.a), note: c.mood === "you" ? "needs you" : "no topic yet", hue: 0, you: c.mood === "you", busy: true, after: "" })),
  ];
  const all = rows.length;
  if (many() && all > LANE) rows = rows.map((r, i) => [r, (r.you ? 0 : r.busy || r.after ? 1 : 2) * 100 + i]).sort((a, b) => a[1] - b[1]).slice(0, LANE).map(([r]) => r);
  const { now: at } = snapshot.glance;
  return {
    name, rows, landed, more: all - rows.length, asks: questions(), target: topics[0]?.target || snapshot.defaultBranch, dead: dead(),
    pose: poseOf(at), at: at.doing?.topic, says: el("span", "says", ...nowText(at, snapshot.glance.blocked[0])),
    starts: rows.flatMap((r) => (r.t ? r.t.members : [r.c.a])).map((a) => msOf(a.startedAt)).concat(landed.map((r) => msOf(r.landedAt))),
  };
}

function drawMap() {
  const nav = $("map"), art = nav.querySelector("svg"), box = nav.querySelector("div"), now = Date.now();
  const all = many(), lanes = [...repos.keys()].map((name) => within(name, () => laneOf(name)));
  nav.hidden = !all && lanes[0].rows.every((r) => !r.t);
  nav.classList.toggle("many", all);
  if (nav.hidden) return;
  const W = width(), p = phone(), n = narrow(), sel = current();
  const starts = lanes.flatMap((l) => l.starts).filter(Number.isFinite);
  // At most a day: what is older comes in from the left edge.
  const t0 = Math.max(now - 24 * HOUR, Math.min(now - HOUR, ...starts) - 5 * MIN);
  const left = !all || p ? 0 : n ? 208 : W > 1500 ? 330 : 290; // the names of the repos
  const xl = left + (p ? 12 : all ? 14 : 28), xr = W - (p ? 8 : 28), xNow = Math.round(xl + (xr - xl) * (p ? 0.42 : all ? 0.52 : 0.6)), row = p ? 38 : 36;
  const X = (t) => Math.max(all && !p ? xl : -10, xl + ((Math.min(t, now) - t0) / (now - t0)) * (xNow - xl));
  const mainW = all ? (p ? 7 : 10) : p ? 10 : 16;

  let y = all ? 28 : 0;
  for (const l of lanes) {
    l.top = y;
    l.main = all ? y + (p ? 66 : 32) : l.landed.length ? (n ? 62 : 92) : 46;
    l.y = (i) => l.main + (all ? 32 : p ? 36 : 38) + i * row;
    const last = l.rows.length + (l.more ? 1 : 0) - 1;
    l.bottom = all ? Math.max(last < 0 ? l.main + 16 : l.y(last) + 22, y + (p ? 0 : last < 0 ? 56 : 92)) : l.y(last) + 26;
    y = l.bottom + (all ? 6 : 0);
    // The lowest topic turns to main last, so that no line crosses another.
    const spread = Math.min(p ? 16 : 44, (xr - xNow) / 3 / l.rows.length);
    l.rows.forEach((r, i) => { r.lane = l; r.i = i; r.xe = xr - (l.rows.filter((x) => x.t).length - 1 - i) * spread - (p ? 8 : 30); });
  }
  const height = all ? y : lanes[0].bottom;

  // A topic lands left of the one that waits for it, and the topics above it move along.
  const ties = [];
  if (!p) for (const l of lanes) for (const r of l.rows) {
    if (!r.after) continue;
    const [repo, id] = r.after.split(":"), first = lanes.find((x) => x.name === repo)?.rows.find((x) => x.t && x.id === id && !x.t.landed);
    if (first) ties.push({ first, then: r });
  }
  for (let turn = 0; turn < ties.length; turn++) for (const { first, then } of ties) {
    const gap = n ? 40 : 104;
    if (first.xe <= then.xe - gap) continue;
    first.xe = Math.max(xNow + 70, then.xe - gap);
    for (const r of first.lane.rows) if (r.i < first.i) r.xe = Math.min(r.xe, first.xe - (first.i - r.i) * 16);
  }

  nav.style.height = `${height}px`;
  art.replaceChildren();
  const labels = [];
  const label = (cls, x, top, ...text) => { const s = el("span", `at ${cls}`, ...text); s.style.left = `${x}px`; s.style.top = `${top}px`; labels.push(s); return s; };
  if (all) { const l = lanes.find((x) => x.name === shown); svg("rect", { x: p ? 4 : 12, y: l.top, width: W - (p ? 8 : 24), height: l.bottom - l.top, rx: 10, fill: "var(--channel)", opacity: 0.6 }, art); }
  const step = STEPS.find((s) => (now - t0) / s <= (p ? 3 : 6)) || STEPS.at(-1);
  const shift = new Date(now).getTimezoneOffset() * MIN;
  for (let t = Math.ceil((t0 - shift) / step) * step + shift; X(t) < xNow - (p ? 40 : 52); t += step) {
    svg("path", { d: `M${X(t)} 24V${height}`, stroke: all ? "var(--line)" : "var(--channel)", "stroke-width": all ? 1 : 1.5, opacity: all ? 0.5 : 1 }, art);
    label("tick", Math.max(20, X(t)), 2, hhmm(t));
  }
  svg("rect", { x: xNow, y: 26, width: W - xNow, height: height - 26, fill: mix("var(--ink)", 5, all ? "transparent" : "var(--ground)") }, art);
  label("tick now", xNow, 2, "now");
  for (const l of lanes) within(l.name, () => drawLane(l, { W, p, n, all, X, xl, xr, xNow, t0, now, mainW, art, label }));

  const used = []; // so that two arrows never read as one
  for (const { first, then } of ties) {
    let x = first.xe + 14;
    while (used.some((u) => Math.abs(u - x) < 16)) x += 16;
    used.push(x);
    const from = first.lane.main, to = then.lane.y(then.i), down = to > from ? 1 : -1;
    svg("path", { d: `M${x} ${from + 9 * down}V${to - 10 * down}`, fill: "none", stroke: "var(--ink)", "stroke-width": 2.5, "stroke-dasharray": "1 7", "stroke-linecap": "round" }, art);
    svg("path", { d: `M${x - 6} ${to - 15 * down}L${x} ${to - 8 * down}L${x + 6} ${to - 15 * down}`, fill: "none", stroke: "var(--ink)", "stroke-width": 2.5, "stroke-linecap": "round", "stroke-linejoin": "round" }, art);
    if (!n) label("lead", x + 9, down > 0 ? to - 28 : to + 8, "lands first");
  }

  const room = (all && !p ? Math.min(W, ...lanes.flatMap((l) => l.rows.map((r) => r.xe - 14))) : W) - xNow - 10;
  const place = (b, l, i) => { b.style.left = `${xNow}px`; b.style.top = `${l.y(i) - 14}px`; b.style.maxWidth = `${Math.max(110, room)}px`; return b; };
  const tag = (l, r) => {
    const b = place(button(`tag${r.you ? " you" : ""}${r.after ? " waits" : ""}`, `tag ${l.name} ${r.id} ${r.agent || ""}`, () => choose(r.id, r.agent, l.name), el("b", "", r.title), el("span", "", r.note)), l, r.i);
    b.title = r.after ? within(l.name, () => `${r.title} waits until ${afterTitle(r.after)} has landed`) : "";
    b.style.setProperty("--hue", `var(--h${r.hue})`);
    if (!r.agent) b.setAttribute("aria-current", String(l.name === shown && r.id === sel));
    return b;
  };
  const head = (l) => {
    const b = button(`lane${l.dead ? " dead" : ""}`, `lane ${l.name}`, () => choose(null, null, l.name), el("b", "", nameOf(l.name)), l.asks > 0 && el("i", "", `${l.asks}`), l.says);
    if (l.asks) b.querySelector("i").setAttribute("aria-label", `${plural(l.asks, "question")} for you`);
    b.setAttribute("aria-current", String(l.name === shown));
    Object.assign(b.style, { top: `${l.top}px`, width: p ? "calc(100% - 8px)" : `${left - 12}px`, height: p ? "54px" : `${l.bottom - l.top}px` });
    return b;
  };
  rebuild(box, [W, Math.floor(now / MIN), sel, shown, height, lanes.map((l) => [l.name, all && l.says.textContent, l.dead, l.asks, l.more, l.top, l.rows.map((r) => [r.id, r.title, r.note, r.hue, r.after, r.agent, r.you, r.xe]), l.landed])], () => [
    ...labels,
    ...lanes.flatMap((l) => [
      all && head(l), ...l.rows.map((r) => tag(l, r)),
      l.more > 0 && place(button("tag more", `more ${l.name}`, () => choose(null, null, l.name), `and ${l.more} more`), l, l.rows.length),
    ]),
  ]);
  placeMinis(all ? lanes : [], xNow, p);
}

function drawLane(l, { W, p, n, all, X, xl, xr, xNow, t0, now, mainW, art, label }) {
  const { main, landed, rows } = l, ink = l.dead ? "var(--line)" : "var(--ink)", bg = "var(--ground)", x0 = all && !p ? xl : 0;
  label("target", W - (p ? 8 : 24), main - (all ? 27 : 32), l.target);
  outline(art, `M${xNow} ${main}H${W - (all ? 24 : 0)}`, mainW, ink, bg);
  solid(art, `M${x0} ${main}H${xNow}`, mainW, ink);

  let lastX = -99;
  const topics = rows.filter((r) => r.t).map((r) => r.t);
  const hueOfRun = (r) => { const id = Object.keys(snapshot.runs).find((k) => snapshot.runs[k] === r); return `var(--h${topics.find((t) => t.id === id)?.hue ?? 0})`; };
  landed.forEach((r, i) => {
    const x = X(msOf(r.landedAt)), hue = hueOfRun(r), number = /\/pull\/(\d+)/.exec(r.pr)?.[1];
    const dot = svg("circle", { cx: x, cy: main, r: mainW / 2 + 3, fill: hue, stroke: "var(--ground)", "stroke-width": 3, "data-landed": `${l.name} ${r.pr}` }, art);
    svg("title", {}, dot).textContent = r.title;
    if (all) return; // no room for names; the history has them
    if (n) { if (x - lastX > 40 && x < xNow - 24) { label("tick", x, main - 30, number ? `#${number}` : ""); lastX = x; } return; }
    const high = i % 2 === landed.length % 2;
    svg("path", { d: `M${x} ${main - 9}V${main - (high ? 37 : 18)}`, stroke: hue, "stroke-width": 2 }, art);
    label("land", Math.max(x + 12, 170), main - (high ? 56 : 36), el("b", "", r.title.length > 26 ? `${r.title.slice(0, 25)}…` : r.title), number ? ` #${number}` : "");
  });

  for (const { t, c, i, xe } of rows) {
    const y = l.y(i);
    if (c) { solid(art, `M${X(msOf(c.a.startedAt) || t0)} ${y}H${xNow}`, 5, c.mood === "you" ? "var(--you)" : "var(--h0)"); continue; }
    const hue = `var(--h${t.hue})`, k = p ? 0.28 : 0.36, gap = p ? 7 : 9;
    const people = [...t.members].slice(0, 5), widths = people.map((a) => thick(size(a), k)), total = widths.reduce((a, b) => a + b + 1, -1);
    if (t.landed) solid(art, `M${X(msOf(t.run.landedAt))} ${y}V${main}`, Math.min(9, total), hue);
    else {
      outline(art, `M${xNow} ${y}H${xe - 14}Q${xe} ${y} ${xe} ${y - 14}V${main + mainW / 2}`, Math.max(4, Math.min(16, total)), hue, bg);
      if (t.held) solid(art, `M${xe - 22} ${y - 9}V${y + 9}`, 7, "var(--you)");
    }
    let off = -total / 2;
    people.forEach((a, j) => {
      const w = widths[j], own = y + (j - (people.length - 1) / 2) * gap, shared = y + off + w / 2, x = X(msOf(a.startedAt) || t0);
      off += w + 1;
      const end = t.landed ? X(msOf(t.run.landedAt)) : xNow, isIn = t.joined.includes(a), needs = wants(a);
      const join = isIn && t.events.find((e) => e.joined && e.agent === a.id)?.at;
      const xj = join ? Math.min(X(msOf(join)), end - 12) : 0;
      const color = needs ? "var(--you)" : isIn ? hue : mix(hue, 48, bg);
      solid(art, xj > x + 28 ? `M${x} ${own}H${xj - 26}C${xj - 4} ${own} ${xj - 12} ${shared} ${xj + 12} ${shared}H${end}` : `M${x} ${own}H${end}`, w, color);
      if (groupOf(a) === "working" && !l.dead) moving(art, `M${Math.max(x, xNow - 130)} ${own}H${end}`, Math.min(2, w / 2), hue);
      if (msOf(a.startedAt) > t0) svg("circle", { cx: x, cy: own, r: Math.max(3, w / 2 + 1.5), fill: color }, art);
    });
    if (t.cards.some((x) => overlapsOf(x.a, true).length)) svg("circle", { cx: xNow - (p ? 12 : 14), cy: y + 4, r: 6, fill: "var(--clash)", stroke: "var(--ground)", "stroke-width": 2 }, art);
  }
}

// Every repo has its own Weaver: at the topic it works on, else beside the name.
const minis = new Map();
function placeMinis(lanes, xNow, p) {
  for (const [name, m] of minis) if (!lanes.some((l) => l.name === name)) { m.remove(); minis.delete(name); }
  for (const l of lanes) {
    let m = minis.get(l.name);
    if (!m) {
      m = el("div", "who mini");
      m.setAttribute("aria-hidden", "true");
      minis.set(l.name, m);
      $("map").append(m);
    }
    const r = POSE_AT.has(l.pose) && l.rows.find((x) => x.t && x.id === l.at);
    paintPose(m, l.pose);
    m.style.setProperty("--hue", `var(--h${r ? r.hue : 0})`);
    m.style.transform = r ? `translate(${xNow - (p ? 52 : 74)}px, ${l.y(r.i) - 24}px)` : `translate(${p ? 8 : 20}px, ${l.top + 4}px)`;
    if (!m.classList.contains("placed")) requestAnimationFrame(() => m.classList.add("placed"));
  }
}

function draw() {
  if (!repos.size || !width()) return;
  drawMap();
  for (const c of cols.values()) drawColumn(c);
  placeWho();
}

// ---- motion: only what changed moves, and it moves the way the work went

const OUT = "cubic-bezier(.16, 1, .3, 1)";
const lively = () => !still.matches && !document.hidden && !document.documentElement.hasAttribute("data-swap");

function measure() {
  const nodes = new Map();
  for (const n of $("main").querySelectorAll("[data-flip]")) {
    const r = n.getBoundingClientRect();
    if (r.width) nodes.set(n.dataset.flip, { r, n, you: n.classList.contains("you"), mode: cols.get(n.closest(".col")?.dataset.flip.slice(4))?.mode });
  }
  return { nodes, risen: new Map([...cols].map(([id, c]) => [id, c.risen])), joined: new Set(model?.topics.flatMap((t) => t.joined.map((a) => a.id))) };
}

function pop(node, delay = 0) {
  if (!node) return;
  node.style.transformBox = "fill-box";
  node.style.transformOrigin = "center";
  node.animate([{ transform: "scale(1)" }, { transform: "scale(1.7)", offset: 0.35 }, { transform: "scale(1)" }], { duration: 520, delay, easing: OUT });
}

// A drop of light goes up the branch, from where work joined to where it is now.
function pulse(c, delay = 0) {
  if (!c.fill) return;
  const y = Number(c.fill.getAttribute("y")), h = Number(c.fill.getAttribute("height"));
  const light = svg("rect", { x: c.fill.getAttribute("x"), y, width: 11, height: Math.min(34, h), rx: 5, fill: "var(--ink)", opacity: 0 }, c.svg);
  light.animate([{ transform: `translateY(${Math.max(0, h - 34)}px)`, opacity: 0.9 }, { transform: "translateY(0)", opacity: 0 }], { duration: 700, delay, easing: "cubic-bezier(.3, 0, .2, 1)" }).finished.then(() => light.remove(), () => {});
}

function animate(before) {
  if (!before || !lively() || !before.nodes.size) return;
  const after = measure();
  for (const [key, now] of after.nodes) {
    const was = before.nodes.get(key);
    if (was && was.mode !== now.mode) continue;
    if (!was) {
      now.n.animate([{ opacity: 0, transform: "translateX(-16px)" }, { opacity: 1, transform: "none" }], { duration: 420, easing: OUT, fill: "backwards", delay: key.startsWith("past") ? 380 : 0 });
      continue;
    }
    const dx = was.r.left - now.r.left, dy = was.r.top - now.r.top;
    // Columns only slide sideways: what grows above them already moves them down.
    if (key.startsWith("col") ? Math.abs(dx) > 1 : Math.abs(dy) > 1) now.n.animate([{ transform: `translate(${dx}px, ${key.startsWith("col") ? 0 : dy}px)` }, { transform: "none" }], { duration: 420, easing: OUT });
    if (now.you && !was.you) {
      now.n.animate([{ clipPath: "inset(0 100% 0 0 round 9px)" }, { clipPath: "inset(0 0 0 0 round 9px)" }], { duration: 480, easing: OUT });
      now.n.animate([{ boxShadow: "0 0 0 0 var(--you)" }, { boxShadow: "0 0 0 9px transparent" }], { duration: 900, delay: 380 });
    }
  }
  for (const [id, c] of cols) {
    const old = before.risen.get(id), t = c.topic;
    if (!old || !c.risen) continue;
    const arrived = t.joined.filter((a) => !before.joined.has(a.id));
    for (const a of arrived) fly(before.nodes.get(`agent ${a.id}`), c);
    if (arrived.length && t.stage < 4) pulse(c, 420);
    const grown = c.risen.above - old.above;
    if (c.fill && Math.abs(grown) > 1) {
      const full = Number(c.fill.getAttribute("height"));
      c.fill.style.transformBox = "fill-box";
      c.fill.style.transformOrigin = "bottom";
      c.fill.animate([{ transform: `scaleY(${Math.max(0, full - grown) / full})` }, { transform: "none" }], { duration: t.stage === 4 ? 800 : 600, easing: OUT });
    }
    if (c.risen.stage >= 3 && old.stage < 3) pop(c.dots[0], 260);
    if (c.risen.stage >= 2 && old.stage < 2) pop(c.dots[1], 160);
    if (c.risen.stage === 4 && old.stage < 4) land(c);
  }
}

// The agent's card shrinks into the branch it joined.
function fly(was, c) {
  if (!was?.n || was.mode === "rail") return;
  const ghost = was.n.cloneNode(true), to = c.svg.getBoundingClientRect(), { r } = was;
  ghost.classList.add("flight");
  ghost.setAttribute("aria-hidden", "true");
  ghost.inert = true;
  ghost.style.setProperty("--hue", c.node.style.getPropertyValue("--hue"));
  Object.assign(ghost.style, { left: `${r.left}px`, top: `${r.top}px`, width: `${r.width}px`, height: `${r.height}px`, transformOrigin: "0 0" });
  document.body.append(ghost);
  const dx = to.left + c.at.x - 6 - r.left, dy = to.top + c.rows.now.offsetTop + 15 - r.top;
  ghost.animate([
    { transform: "none", opacity: 1, clipPath: "inset(0 round 9px)" },
    { transform: `translate(${dx}px, ${dy}px) scale(.05, .16)`, opacity: 0.9, clipPath: "inset(0 round 60px)" },
  ], { duration: 560, easing: "cubic-bezier(.5, 0, .2, 1)" }).finished.finally(() => ghost.remove());
}

// The one big moment: the branch reaches main, and main takes its colour for a second.
function land(c) {
  const box = $("cols"), wash = el("div", "wash"), x = c.node.offsetLeft + c.at.x;
  wash.style.background = c.node.style.getPropertyValue("--hue");
  Object.assign(wash.style, { left: "0", top: `${c.node.offsetTop + c.mainAt - 6}px`, width: `${box.scrollWidth}px` });
  box.style.position = "relative";
  box.append(wash);
  const closed = `inset(0 ${box.scrollWidth - x}px 0 ${x}px)`;
  wash.animate([{ clipPath: closed, opacity: 1 }, { clipPath: "inset(0)", opacity: 1, offset: 0.55, easing: "ease-in" }, { clipPath: "inset(0)", opacity: 0 }], { duration: 1500, delay: 420, easing: OUT, fill: "both" }).finished.finally(() => wash.remove());
  const dots = $("map").querySelectorAll("[data-landed]");
  pop(dots[dots.length - 1], 700);
}

// ---- the page

// The clicked topic grows while the others give way.
function choose(topic, agent, repo = shown) {
  chosen = many() ? repo : "";
  picked = topic;
  open = agent || (narrow() || repo !== shown ? null : open);
  tie = null;
  const go = () => { render(); reveal(topic); };
  if (!document.startViewTransition || !lively()) { go(); return; }
  const name = () => [...cols.values()].forEach((c, i) => { c.node.style.viewTransitionName = `topic-${i}`; });
  name();
  document.documentElement.toggleAttribute("data-swap", true);
  document.startViewTransition(() => { go(); name(); }).finished.finally(() => {
    for (const c of cols.values()) c.node.style.viewTransitionName = "";
    document.documentElement.removeAttribute("data-swap");
  });
}

function reveal(topic) {
  const box = $("cols"), node = cols.get(topic)?.node || (many() && $("open"));
  if (!node) return;
  if (box.scrollWidth > box.clientWidth) node.scrollIntoView({ block: "nearest", inline: "nearest" });
  // On a phone the map can fill the screen: show what the tap opened.
  if (node.getBoundingClientRect().top > innerHeight - 160) node.scrollIntoView({ block: "start", behavior: lively() ? "smooth" : "auto" });
}

// ---- the glance: what the integrator does, and who asks

const strong = (text) => el("b", "", text);
const agentName = (id) => { const a = snapshot.agents.find((x) => x.id === id); return a ? titleOf(a) : "an agent"; };
const VERB = { merge: "Merging ", sync: "Sharing the work of ", test: "Testing ", blame: "Finding what broke ", land: "Landing " };
const STEP = { queue: "waits for another test run, ", push: "opens the pull request, ", checks: "waits for the checks, ", merge: "merges the pull request, " };
const STOPPED = { t3: "T3 Code is not answering", missing: "its thread is gone", settled: "its thread is settled" };
const NEWS = { request: ["click", "of yours"], linked: ["topic", "landed in another repo"], gone: ["topic", "gone from another repo"], worktree: ["new worktree"], untold: ["agent", "to inform"], conflict: ["new conflict"], finished: ["finished agent"], late: ["agent", "to remind"], stuck: ["finished agent", "to land"] };

function blockText(b) {
  const t = strong(topicTitle(b.topic));
  switch (b.kind) {
    case "you": return [t, " waits for your answer"];
    case "hold": return [t, " is on hold until you release it"];
    case "conflict": return [t, ` has a conflict in ${base(b.files[0] || "a file")}, the integrator resolves it`];
    case "failed": return [t, " has failing tests"];
    case "uncommitted": return [t, " waits until ", strong(agentName(b.agent)), " has committed"];
    case "after": return [t, " waits until ", strong(afterTitle(b.after)), " has landed"];
    case "gone": return [t, " waits for ", strong(afterTitle(b.after)), ", which is gone. The integrator plans again"];
    default: return [t, " has a pull request that is not merged yet"];
  }
}

function doingText({ command, topic, step, at }) {
  const usual = command === "test" && !step && testShare({ testing: at })[0];
  return [VERB[command], strong(topicTitle(topic)), el("span", "", " ", STEP[step] || "", stamp(at, "ran"), usual ? ` of about ${usual < 90 ? `${usual} s` : `${Math.round(usual / 60)} min`}` : "")];
}

function nowText({ kind, reason, doing, news, count }, first) {
  const soft = (...text) => el("span", "", " ", ...text);
  if (lost) return ["Stopped", soft("no contact with the integrator")];
  if (dead()) return ["Stopped", soft("its program has crashed. Start it again from its thread")];
  if (kind === "stopped") return ["Stopped", soft(STOPPED[reason])];
  if (kind === "you") return ["Waiting for your answer"];
  if (kind === "command") return doingText(doing);
  if (kind === "thinking") return ["Thinking", soft(snapshot.agents.find((a) => a.integrator)?.activity || "")];
  if (kind === "soon") return ["Starting in a moment", soft(Object.keys(NEWS).filter((k) => news[k]).map((k) => [plural(news[k], NEWS[k][0]), NEWS[k][1]].filter(Boolean).join(" ")).join(", "))];
  if (kind === "waiting") return ["Working in the background"];
  const why = { you: ["it asked you something"], blocked: first && blockText(first), working: [`${plural(count, "agent")} still working`] }[reason];
  return ["Idle", soft(...(why || ["nothing to do"]))];
}

function nextText({ action, topic, agent }) {
  const t = strong(topicTitle(topic));
  if (action === "wait") return ["Next: when ", strong(agentName(agent)), " finishes, go on with ", t];
  return [`Next: ${action === "merge" ? "merge new work into" : action} `, t];
}

function icon(...paths) {
  const node = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  node.setAttribute("viewBox", "0 0 40 40");
  node.setAttribute("aria-hidden", "true");
  for (const d of paths) svg("path", { d }, node);
  return node;
}

function renderGlance() {
  const { now, also, next, blocked } = snapshot.glance, stop = lost || dead() || now.kind === "stopped";
  const shown = blocked.slice(0, 3);
  const names = [...snapshot.plan.topics.map((t) => t.title), ...snapshot.agents.map((a) => a.title)];
  rebuild($("now"), [snapshot.repo, lost, dead(), now, names, blocked[0], now.kind === "thinking" && snapshot.agents.find((a) => a.integrator)?.activity], () => nowText(now, blocked[0]));
  rebuild($("then"), [stop, also, next, blocked, names], () => (stop ? [] : [
    ...also.map((d) => el("p", "", icon("M12 7L33 20L12 33Z"), el("span", "", ...doingText(d)))),
    next && el("p", "", icon("M6 20H34M22 8L34 20L22 32"), el("span", "", ...nextText(next))),
    // An idle integrator already says the first one.
    ...shown.filter((b) => !(now.reason === "blocked" && b === shown[0])).map((b) => el("p", "", icon("M20 5A15 15 0 1 0 20 35A15 15 0 1 0 20 5", "M10 30L30 10"), el("span", "", ...blockText(b)))),
    blocked.length > shown.length && el("p", "", `and ${blocked.length - shown.length} more`),
  ]));
}

function renderAsks() {
  const box = $("asks"), rows = [];
  for (const repo of repos.keys()) within(repo, () => {
    const { decisions } = snapshot.plan;
    for (const d of decisions) rows.push({ repo, at: "", key: [d, asked({ decision: d.id })?.option, canAct(), uptake()], open: !asked({ decision: d.id }), make: () => choice(d) });
    for (const a of askers()) {
      const col = model.columns.find((t) => t.members.some((m) => m.id === a.id)), at = waitingSince(a) || "";
      rows.push({ repo, at: at || "~", key: [a.id, titleOf(a), wish(a), at, a.link, col?.title], open: true, make: () => question(a, col, repo) });
    }
  });
  rows.sort((x, y) => x.at.localeCompare(y.at)); // the integrators' own decisions first
  rebuild(box, [many(), rows.map((r) => [r.repo, r.key])], () => (rows.length ? rows.map((r) => within(r.repo, r.make)) : [el("li", "calm", "Nothing needs you.")]));
  const n = rows.filter((r) => r.open).length;
  box.toggleAttribute("data-many", rows.length > 3);
  document.title = `${n ? `(${n}) ` : ""}${many() ? "Integrators" : `${lastPart(snapshot.repo)} integrator`}`;
}

function question(a, col, repo) {
  const name = a.integrator ? "The integrator" : col ? button("", `say ${repo} ${a.id}`, () => choose(col.id, a.id, repo), titleOf(a)) : el("span", "", titleOf(a));
  const from = [col && !col.loose && col.title, many() && nameOf(repo)].filter(Boolean).map((x) => `, ${x}`).join("");
  const li = el("li", "ask", icon("M4 9Q4 4 9 4H31Q36 4 36 9V25Q36 30 31 30H19L10 37V30H9Q4 30 4 25Z", "M15.5 14Q16 10 20 10T24.5 14Q24.5 17 20 18.500", "M20 24.2V24.3"), el("div", "", strong(wish(a)), el("p", "", name, from)), stamp(waitingSince(a), "ago"), answer(a));
  li.dataset.flip = `ask ${repo} ${a.id}`;
  return li;
}

function renderDone() {
  const { done } = model, shown = done.slice(0, 5), columnOf = (a) => model.columns.find((t) => t.members.some((m) => m.id === a.id))?.id;
  $("done").hidden = done.length === 0;
  rebuild($("done").querySelector("ul"), [shown.map((a) => [a.id, titleOf(a), a.updatedAt, a.link, columnOf(a)]), done.length, snapshot.glance.ready], () => [
    ...shown.map((a) => {
      const col = columnOf(a);
      const name = col ? button("", `done ${a.id}`, () => choose(col, a.id), titleOf(a)) : t3Link(a) ? Object.assign(link(titleOf(a), a.link, `done ${a.id}`), { className: "" }) : strong(titleOf(a));
      return el("li", "", name, snapshot.glance.ready.includes(a.id) ? " waits to land, " : " ", stamp(a.updatedAt, "ago"));
    }),
    done.length > shown.length && el("li", "", `and ${done.length - shown.length} more`),
  ]);
}

// ---- the integrator itself: an octopus that sits where the work is

const line = (d, cls) => ["path", { d, class: cls || "" }];
const disc = (cx, cy, r, cls) => ["circle", { cx, cy, r, class: cls }];
const group = (attrs, ...parts) => ["g", attrs, ...parts];
const HEAD = line("M-24 8V-12A24 24 0 0 1 24 -12V8Q24 15 17 15H-17Q-24 15 -24 8Z", "skin");
const EYES = (y) => [disc(-9, y, 4.5, "dark"), disc(9, y, 4.5, "dark")];
const POSES = {
  merge: [line("M-47 49Q-45 24 -31 10", "yarn"), line("M47 49Q45 24 31 10", "yarn"), group({ class: "tug" }, line("M-18 12Q-30 20 -31 8")), group({ class: "tug back" }, line("M18 12Q30 20 31 8")), HEAD, ...EYES(-3), line("M-9 16Q-10 26 -5 32M9 16Q10 26 5 32")],
  test: [line("M-14 16Q-18 28 -26 30M-2 16V32M10 16Q12 27 18 32"), HEAD, disc(-8, -6, 4.5, "dark"), line("M5 -6H13", "face"), group({ class: "scan" }, line("M18 14Q34 20 33 10"), disc(33, -3, 13, "lens"), line("M26 -3H40"))],
  land: [...[0, 1, 2].map((i) => line("M-12 43L0 32L12 43", `rise r${i}`)), group({ class: "push" }, line("M-18 0Q-34 -10 -26 -35M18 0Q34 -10 26 -35"), HEAD, ...EYES(-14), line("M-6 3H6", "face"), ["rect", { x: -36, y: -49, width: 72, height: 13, rx: 4, class: "skin" }])],
  think: [line("M-14 16Q-24 22 -16 29M0 16Q-6 25 2 31M14 16Q24 22 16 29"), HEAD, disc(-9, -9, 8, "pale"), disc(9, -9, 8, "pale"), group({ class: "look" }, disc(-9, -9, 3.8, "ink"), disc(9, -9, 3.8, "ink")), group({ class: "turn" }, disc(0, -46, 4.5, "ink"), disc(41, 23, 4.5, "ink"), disc(-41, 23, 4.5, "ink"))],
  idle: [group({ transform: "translate(0 12)" }, line("M-18 13Q-30 22 -40 20M18 13Q30 22 40 20M-7 15Q-10 22 -18 22M7 15Q10 22 18 22"), HEAD, line("M-14 -5q5 5 10 0M4 -5q5 5 10 0", "face"))],
  stopped: [group({ transform: "rotate(-14) translate(0 6)" }, line("M-16 15L-22 34M-5 16L-7 36M7 16L8 36M17 15L24 32"), HEAD, line("M-13 -13l8 8m0 -8l-8 8M5 -13l8 8m0 -8l-8 8", "face"))],
};
const POSE = { merge: "merge", sync: "merge", test: "test", blame: "test", land: "land" };
const POSE_AT = new Set(Object.values(POSE)); // the poses that have a place
const poseOf = ({ kind, doing }) => (lost || dead() || kind === "stopped" ? "stopped" : kind === "command" ? POSE[doing.command] : ["thinking", "soon", "waiting"].includes(kind) ? "think" : "idle");
const paint = (parts, parent) => parts.forEach(([tag, attrs, ...inner]) => paint(inner, svg(tag, attrs, parent)));

// Weaver sits in the column of the topic. A narrow column only has room for a small copy, so the big one stays in the banner.
function placeWho() {
  const { now, also } = snapshot.glance, { kind, doing } = now, pose = poseOf(now);
  const c = POSE[doing?.command] === pose && cols.get(doing.topic), far = Boolean(c?.at && !c.roomy);
  seat($("who"), pose, c, !far);
  const spots = new Map(); // topic -> pose, for the small copies
  if (far) spots.set(doing.topic, pose);
  if (kind === "command" && !lost) for (const d of also) if (cols.get(d.topic)?.at && d.topic !== doing.topic) spots.set(d.topic, POSE[d.command]);
  for (const m of document.querySelectorAll(".mark")) if (!spots.has(m.dataset.topic)) m.remove();
  for (const [topic, p] of spots) {
    let m = [...document.querySelectorAll(".mark")].find((n) => n.dataset.topic === topic);
    if (!m) {
      m = el("div", "who mark");
      m.dataset.topic = topic;
      m.setAttribute("aria-hidden", "true");
      document.body.append(m);
    }
    seat(m, p, cols.get(topic), true);
  }
}

function paintPose(who, pose) {
  if (who.dataset.pose === pose) return;
  who.dataset.pose = pose;
  who.replaceChildren();
  paint(POSES[pose], svg("svg", { viewBox: "-50 -50 100 100" }, who));
}

function seat(who, pose, c, inside) {
  paintPose(who, pose);
  inside = inside && c?.at;
  const at = (inside ? c.node : $("dock")).getBoundingClientRect(), page = document.body.getBoundingClientRect();
  let x = at.left + at.width / 2, y = at.top + at.height / 2, scale = at.width / 132;
  if (inside) {
    scale = c.roomy ? 1 : 0.42;
    x = at.left + c.at.x;
    y = at.top + { merge: c.at.now + 14, test: c.at.tests, land: c.at.main + 6 + 65 * scale }[pose];
  }
  who.style.setProperty("--hue", c ? `var(--h${c.topic.hue})` : "var(--h0)");
  who.style.transform = `translate(${x - page.left - 66}px, ${y - page.top - 66}px) scale(${scale})`;
  if (!who.classList.contains("placed")) requestAnimationFrame(() => who.classList.add("placed"));
}

function renderHealth() {
  let notice = "";
  if (lost) {
    notice = "Lost contact with the integrator. Retrying. If this lasts, start it again from its thread.";
  } else if (snapshot?.t3Error) {
    const since = snapshot.t3SeenAt ? ` Agents are shown as of ${hhmm(snapshot.t3SeenAt)}.` : "";
    notice = `T3 Code is not answering.${since} Check that T3 Code is running.`;
  }
  setText($("notice"), notice);
  setText($("live"), lost ? "offline" : snapshot?.t3Error ? "outdated" : snapshot ? "live" : "connecting");
  $("live").toggleAttribute("data-old", !snapshot || Boolean(snapshot.t3Error));
  document.body.toggleAttribute("data-lost", lost);
  // A page that knows nothing new must not look alive.
  document.body.toggleAttribute("data-frozen", lost || Boolean(snapshot?.t3Error));
  $("cols").toggleAttribute("data-frozen", Boolean(snapshot && dead()));
  if (lost && snapshot) { renderGlance(); draw(); }
}

function renderFolds() {
  const { finished } = model, box = $("finished");
  box.hidden = finished.length === 0;
  setText(box.querySelector("summary"), `Settled (${finished.length})`);
  // Hundreds of them can pile up; build them when asked for.
  const shown = box.open ? finished : [];
  rebuild(box.querySelector("ul"), [shown.map(agentView), open, narrow(), shown.some((a) => a.id === open) && aboutView(shown.find((a) => a.id === open))], () => shown.map((a) => card({ a, mood: "idle" }, { id: "", members: [] }, "list")));
  const { history } = snapshot, log = $("history");
  log.hidden = history.length === 0;
  rebuild(log.querySelector("ol"), log.open && history, () => (log.open ? history.map((e) => el("li", "", stamp(e.at, "clock"), el("span", "", e.title && el("b", "", e.title), e.title && " ", e.text))) : []));
}

function render() {
  if (!repos.size) { renderHealth(); return; }
  for (const [name, r] of repos) r.model = within(name, buildModel);
  const next = openRepo(), before = next === shown && measure();
  if (next !== shown) {
    // Topics of two repos can have the same id.
    for (const c of cols.values()) c.node.remove();
    cols.clear();
    if (next !== chosen) open = null;
    tie = null;
    shown = next;
  }
  ({ snapshot, model } = repos.get(shown));
  renderHealth();
  // With several repos, what one integrator does belongs to the open part of the page.
  const bar = $("bar"), home = many() ? $("open") : document.body;
  if (bar.parentNode !== home) home.prepend(bar);
  bar.classList.toggle("small", many());
  setText($("which"), many() ? nameOf(shown) : "");
  $("main").setAttribute("aria-busy", "false");
  setText($("repo"), snapshot.repo);
  setText($("predict"), snapshot.predictError ? "Some worktrees could not be compared, so conflicts may be missing." : "");
  $("predict").title = snapshot.predictError;
  renderGlance();
  renderAsks();
  renderDone();
  renderColumns();
  setText($("empty"), model.columns.length ? "" : snapshot.t3SeenAt || snapshot.t3Error ? "No agent is at work. Start one in T3 Code, and it shows up here." : "");
  renderFolds();
  draw();
  animate(before);
}

function connect() {
  source?.close();
  source = new EventSource("api/events");
  source.onmessage = (e) => {
    lost = false;
    const update = JSON.parse(e.data);
    for (const r of update.changed) repos.set(r.snapshot.repo, r);
    const now = update.repos.filter((n) => repos.has(n)).map((n) => [n, repos.get(n)]);
    repos.clear();
    for (const [n, r] of now) repos.set(n, r);
    render();
  };
  source.onopen = () => { lost = false; renderHealth(); };
  source.onerror = () => {
    lost = true;
    renderHealth();
    // The browser retries by itself, except after a refused request.
    if (source.readyState === EventSource.CLOSED) setTimeout(connect, 5000);
  };
}

for (const id of ["finished", "history"]) $(id).addEventListener("toggle", () => { if (model) renderFolds(); });
document.addEventListener("click", (e) => { if (tie && !e.target.closest(".clash")) { tie = null; render(); } });
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape" || !snapshot || e.target.tagName === "SELECT") return;
  if (tie) tie = null;
  else if (narrow() || $("finished").contains(document.activeElement)) open = null;
  else return;
  render();
});
// The watcher slows down when nobody is looking.
document.addEventListener("visibilitychange", () => {
  if (document.hidden) { source?.close(); source = null; } else if (!source) connect();
});
let seenWidth = 0;
new ResizeObserver(() => {
  if (!snapshot) return;
  if (width() !== seenWidth) { seenWidth = width(); document.documentElement.toggleAttribute("data-swap", true); render(); document.documentElement.removeAttribute("data-swap"); }
  else { for (const c of cols.values()) drawColumn(c); placeWho(); } // a font or a long text changed the height
}).observe(document.body);

let minute = 0;
setInterval(() => {
  if (!snapshot || document.hidden) return;
  tickTimes(document);
  for (const c of cols.values()) if (c.topic.tests) drawColumn(c);
  if (Math.floor(Date.now() / MIN) !== minute) { minute = Math.floor(Date.now() / MIN); renderHealth(); renderColumns(); draw(); }
}, 1000);
if (!document.hidden) connect();
