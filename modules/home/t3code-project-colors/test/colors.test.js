const test = require("node:test");
const assert = require("node:assert/strict");
const { isHex, clampTint, resolveColor, projectFromRowLabel } = require("../colors.js");

const defaults = { tint: 12, projects: { bi: "#22C55E" } };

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

test("tint is clamped to 0-40 and defaults to 12", () => {
  assert.equal(clampTint(100), 40);
  assert.equal(clampTint(-5), 0);
  assert.equal(clampTint("20"), 20);
  assert.equal(clampTint(undefined), 12);
  assert.equal(clampTint("abc"), 12);
});

test("project is read after the last comma of a row label", () => {
  assert.equal(projectFromRowLabel("Triage Data Request Inbox, bi"), "bi");
  assert.equal(projectFromRowLabel("Fix a, b and c, airflow-dbt"), "airflow-dbt");
  assert.equal(projectFromRowLabel("No project here"), null);
  assert.equal(projectFromRowLabel(undefined), null);
});
