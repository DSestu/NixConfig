const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { POSES, briefs, look } = require("../pet.js");

const repo = (now, extra = {}) => ({
  alive: true,
  snapshot: {
    agents: [{ threadId: "a", title: "secret" }, { threadId: "t1", integrator: true, link: "https://app.t3.codes/threads/env/t1" }],
    plan: { topics: [{ id: "side", title: "Sidebar work" }] },
    glance: { now },
  },
  ...extra,
});
const see = (now, status) => look(briefs({ changed: [repo(now)] })[0], status);

test("the drawing is the dashboard's", () => {
  const app = fs.readFileSync(path.join(__dirname, "../../dev/integrator/internal/web/page/app.js"), "utf8");
  const source = app.slice(app.indexOf("const line = (d, cls)"), app.indexOf("const POSE = {"));
  assert.deepEqual(POSES, new Function(`${source}; return POSES;`)());
});

test("a command shows its pose and topic", () => {
  assert.deepEqual(see({ kind: "command", doing: { command: "land", topic: "side" } }), { pose: "land", text: "Landing", topic: "Sidebar work" });
  assert.equal(see({ kind: "command", doing: { command: "blame", topic: "gone" } }).topic, "gone");
});

test("asking wins, from the integrator or from T3's row", () => {
  for (const seen of [see({ kind: "you" }), see({ kind: "idle", reason: "you" }), see({ kind: "waiting" }, "approval")]) {
    assert.equal(seen.text, "Needs you");
    assert.equal(seen.asks, true);
  }
});

test("quiet states", () => {
  assert.equal(see({ kind: "waiting" }, "working").text, "Working");
  assert.equal(see({ kind: "soon" }).pose, "think");
  assert.equal(see({ kind: "idle", reason: "nothing" }).text, "Idle");
  assert.equal(see({ kind: "stopped", reason: "t3" }).pose, "stopped");
  assert.equal(see({ kind: "stopped", reason: "settled" }), null);
});

test("only live integrators, and no agent titles", () => {
  assert.deepEqual(briefs({ changed: [repo({ kind: "idle" }, { alive: false }), { alive: true, snapshot: null }] }), []);
  assert.doesNotMatch(JSON.stringify(briefs({ changed: [repo({ kind: "idle" })] })), /secret/);
});
