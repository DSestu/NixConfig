const test = require("node:test");
const assert = require("node:assert/strict");
const { isHex, clampTint, resolveColor, projectFromRowLabel, runEdges, statusKind, changeTracker } = require("../colors.js");

const defaults = { tint: 9, projects: { bi: "#22C55E" } };

test("local pick beats the repo default", () => {
  assert.equal(resolveColor("bi", { bi: "#ff0000" }, defaults), "#ff0000");
});

test("no pick falls back to the repo default, lowercased", () => {
  assert.equal(resolveColor("bi", {}, defaults), "#22c55e");
});

test("unknown project and missing name give no color", () => {
  assert.equal(resolveColor("airflow-dbt", {}, defaults), null);
  assert.equal(resolveColor(null, { bi: "#ff0000" }, defaults), null);
});

test("invalid hex is ignored at both levels", () => {
  assert.equal(resolveColor("bi", { bi: "red" }, defaults), "#22c55e");
  assert.equal(resolveColor("x", {}, { projects: { x: "#fff" } }), null);
  assert.equal(isHex("#12345g"), false);
  assert.equal(isHex("#a1b2c3"), true);
});

test("tint is clamped to 0-40 and defaults to 9", () => {
  assert.equal(clampTint(100), 40);
  assert.equal(clampTint(-5), 0);
  assert.equal(clampTint("20"), 20);
  assert.equal(clampTint(undefined), 9);
  assert.equal(clampTint("abc"), 9);
});

test("project is read after the last comma of a row label", () => {
  assert.equal(projectFromRowLabel("Triage Data Request Inbox, bi"), "bi");
  assert.equal(projectFromRowLabel("Fix a, b and c, airflow-dbt"), "airflow-dbt");
  assert.equal(projectFromRowLabel("No project here"), null);
  assert.equal(projectFromRowLabel(undefined), null);
});

test("consecutive rows with the same key merge; null rows stand alone", () => {
  const e = runEdges(["a", "a", "a", null, "b", "a"]);
  assert.deepEqual(e.map(({ first, last }) => `${+first}${+last}`), ["10", "00", "01", "11", "11", "11"]);
  assert.deepEqual(runEdges([]), []);
});

test("every T3 status label maps to its kind; other text maps to none", () => {
  const expected = {
    Connecting: "connecting", Reconnecting: "connecting", Offline: "offline", "Setting up": "preparing",
    Working: "working", Goal: "goal", Waiting: "waiting", Approval: "approval", Input: "input",
    "Needs you": "action", Request: "request", Limited: "limited", Failed: "failed", Woke: "woke", Done: "done",
  };
  for (const [label, kind] of Object.entries(expected)) assert.equal(statusKind(label), kind, label);
  assert.equal(statusKind(" Done "), "done");
  assert.equal(statusKind("Current"), null);
  assert.equal(statusKind("toString"), null);
  assert.equal(statusKind(undefined), null);
});

test("change tracker fires on a change only, never on first sighting", () => {
  const changed = changeTracker();
  assert.equal(changed("t1", "working"), false);
  assert.equal(changed("t1", "working"), false);
  assert.equal(changed("t1", "done"), true);
  assert.equal(changed("t1", "done"), false);
  assert.equal(changed("t2", "done"), false);
  assert.equal(changed("t1", null), true);
});
