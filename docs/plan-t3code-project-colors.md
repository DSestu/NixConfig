# Plan: T3 Code project colors — V1

Spec: `docs/spec-t3code-project-colors.md` (approved 2026-12-15, autopilot)

## Primary goal

In the hosted T3 Code app, the open project is obvious at a glance: its own
color tints the conversation, toolbar, composer and its sidebar rows, and the
color is picked with one click in the chat header.

## Phase 0: Documentation discovery (done)

> **How this serves the primary goal:** the extension can only hook into
> attributes T3 really renders; this pins them.

Checked in the live app (T3 0.1.17-nightly.20261214, local server, same
client bundle as app.t3.codes):

- Sidebar is a flat list; no `[data-project-folder]` groups render.
- URL: `/<environmentId>/<threadId>`; no project in it.
- Project name: header `button[aria-label^="New thread in "]`; rows
  `[data-testid="sidebar-row-card"][aria-label="<title>, <project>"]`.
- Areas: `[data-workspace-area="conversation"]`, `header[data-chat-header]`,
  `[data-chat-composer-surface]`.
- Allowed Chrome APIs (MV3): `chrome.storage.local.get/set/remove`,
  `chrome.storage.onChanged`, `chrome.runtime.getURL`, `chrome.runtime.reload`,
  `chrome.commands.onCommand`, `chrome.tabs.query/reload`.
- Anti-patterns: no `eval` (MV3 forbids it), no `--load-extension` (removed
  from Google Chrome), no reading T3's React internals.

## Phase 1: Pure color logic + tests

> **How this serves the primary goal:** the right color for the open project
> is decided here; tests keep it correct as the DOM side changes.

- `colors.js`: `resolveColor(name, picks, defaults)`, `isHex`, `clampTint`,
  `projectFromRowLabel`. UMD-style export so Node tests and the content
  script share one file.
- `test/colors.test.js` with `node:test`.
- Verify: `node --test` passes.

## Phase 2: Extension shell + live CSS

> **How this serves the primary goal:** delivers the tint to the page and
> keeps the edit loop under 2 s.

- `manifest.json` (MV3, matches `https://app.t3.codes/*`, storage + tabs
  permissions, Alt+Shift+R command, CSS as web-accessible resource).
- `background.js`: command → reload active tab, then `chrome.runtime.reload()`.
- `project-colors.css`: four rules on `:root[data-pc-project]` with
  `color-mix()`; sidebar rows use their own `--pc-row-color`.
- Verify: `node --check` on JS; manifest parses as JSON.

## Phase 3: Content script

> **How this serves the primary goal:** finds the open project, applies its
> color, and offers the picker.

- `content.js`: selectors block, CSS fetch + `<style>`, observer, swatch +
  hidden color input in the header, row tinting, hook warning after 5 s.
- `defaults.json` with empty `projects`.
- Verify: `node --check`; load in Chrome (manual, by user).

## Phase 4: Verify

- `node --test`, `node --check *.js`, `jq . manifest.json defaults.json`.
- Grep: no `eval`, no host permissions besides app.t3.codes.
- Comment in `modules/home/t3code.nix` pointing at the folder.
- Manual success criteria 1–8 need Chrome with the extension loaded: listed
  for the user as not verified by the agent.
