// Pure color logic, shared by the content script (as globalThis.PC) and the
// Node tests (as a CommonJS module).
(function (root) {
  const HEX = /^#[0-9a-f]{6}$/i;
  const DEFAULT_TINT = 9;

  const isHex = (value) => typeof value === "string" && HEX.test(value);

  function clampTint(value) {
    const n = Number(value);
    if (value === null || value === "" || !Number.isFinite(n)) return DEFAULT_TINT;
    return Math.min(40, Math.max(0, n));
  }

  // Local pick wins, then the repo default, else no color.
  function resolveColor(project, picks, defaults) {
    if (!project) return null;
    const pick = picks?.[project];
    if (isHex(pick)) return pick.toLowerCase();
    const fallback = defaults?.projects?.[project];
    return isHex(fallback) ? fallback.toLowerCase() : null;
  }

  // Sidebar rows are labelled "<thread title>, <project>". Titles may hold
  // commas, so the project is whatever follows the last ", ".
  function projectFromRowLabel(label) {
    if (typeof label !== "string") return null;
    const i = label.lastIndexOf(", ");
    return i > 0 ? label.slice(i + 2) || null : null;
  }

  // Consecutive rows with the same non-null key form one merged block.
  // Returns, per row, whether it opens and/or closes its block.
  function runEdges(keys) {
    return keys.map((key, i) => ({
      first: key === null || keys[i - 1] !== key,
      last: key === null || keys[i + 1] !== key,
    }));
  }

  // T3's English status labels (function UY in its bundle) → animation kind.
  const STATUS_KINDS = {
    Connecting: "connecting",
    Reconnecting: "connecting",
    Offline: "offline",
    "Setting up": "preparing",
    Working: "working",
    Goal: "goal",
    Waiting: "waiting",
    Approval: "approval",
    Input: "input",
    "Needs you": "action",
    Request: "request",
    Limited: "limited",
    Failed: "failed",
    Woke: "woke",
    Done: "done",
  };
  const statusKind = (text) =>
    typeof text === "string" && Object.hasOwn(STATUS_KINDS, text.trim()) ? STATUS_KINDS[text.trim()] : null;

  // Remembers the last value per key. True only when a value seen before
  // changes, so one-off animations skip page load and re-renders.
  function changeTracker() {
    const last = new Map();
    return (key, value) => {
      const changed = last.has(key) && last.get(key) !== value;
      last.set(key, value);
      return changed;
    };
  }

  const api = { isHex, clampTint, resolveColor, projectFromRowLabel, runEdges, statusKind, changeTracker, DEFAULT_TINT };
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.PC = api;
})(globalThis);
