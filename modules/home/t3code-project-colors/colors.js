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

  const api = { isHex, clampTint, resolveColor, projectFromRowLabel, runEdges, DEFAULT_TINT };
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.PC = api;
})(globalThis);
