# Spec: T3 Code project colors — V1

Status: approved (2026-12-15, autopilot; design updated after the live-DOM check below)

## Objective

In T3 Code every project looks the same, so it is easy to type into the wrong
one. V1 gives each project its own color, picked in T3 Code's interface, and
applies it whenever a thread of that project is open. Design 1 + 4b from
[`t3code-project-colors-mockups.html`](t3code-project-colors-mockups.html):

1. The main panel (header, conversation, composer, details) takes the
   project's palette: T3's own surface and border colors mixed with the
   project color.
2. A 3 px line in the project color along the top of the header (no frame
   around the window: dropped after trying it).
3. The sidebar keeps T3's plain background. Each thread card gets a
   faint fill of its own project's color, no outline; the open thread is the
   strongest card.

T3 Code's theme system cannot add interface controls and has no per-project
hook, and the daily client is the hosted `https://app.t3.codes` (fish alias
`t3code`), which a local patch cannot reach. So V1 is an **unpacked Chrome
extension** kept in this repo and loaded straight from the checkout.

User stories:

1. In the chat header, next to the project name, I see a small color swatch.
   Clicking it opens a color picker; picking a color recolors the window at
   once. Alt+click on the swatch resets it.
2. When I open a thread, the tint follows that thread's project. A project
   with no color shows stock T3 Code.
3. My picks live only in this Chrome profile. Default colors live in the repo
   (`defaults.json`) and apply until I override them.
4. While building, I edit a file in the repo and see the change in about
   2 seconds, with no `nh os switch` and no extension-page clicks.

## Tech Stack

- Chrome extension, Manifest V3, plain JavaScript (ES2022), no build step,
  no dependencies
- `chrome.storage.local` for local picks
- CSS with `color-mix()` so tints follow T3's light and dark palettes
- Tests: Node's built-in runner (`node --test`), no packages

## Commands

```
Test:    nix-shell -p nodejs --command "node --test 'modules/home/t3code-project-colors/test/*.test.js'"
Load:    chrome://extensions → Developer mode → Load unpacked → modules/home/t3code-project-colors/
Reload:  Alt+Shift+R in the T3 tab (reloads the extension, then the tab)
Lint:    nix-shell -p nodejs --command "node --check modules/home/t3code-project-colors/*.js"
```

No Nix rebuild in any loop: Chrome reads the folder from the checkout. Google
Chrome dropped `--load-extension`, so loading is a one-time manual step.

## Project Structure

```
modules/home/t3code-project-colors/
  manifest.json        MV3; content script on app.t3.codes and localhost/127.0.0.1:3773 (`t3local`); Alt+Shift+R
  background.js        Service worker: Alt+Shift+R → chrome.runtime.reload() + tab reload; reads the integrator's state
  content.js           Finds the open project, sets attributes, injects the picker
  colors.js            Pure logic: merge defaults and picks, validate hex (tested)
  pet.js               The integrator's pet: drawing, poses, words (tested)
  project-colors.css   The four tint rules, keyed on attributes content.js sets
  defaults.json        Repo defaults: { "tint": 9, "projects": { "<projectKey>": "#hex" } }
  test/                node --test cases for colors.js and pet.js
docs/spec-t3code-project-colors.md   This file
```

`modules/home/t3code.nix` gets a one-line comment pointing at the folder.
No Nix module change is needed.

## Code Style

Match the repo: small files, comments only for the why. Content script talks
to the page through two attributes on `<html>`, never through T3 internals:

```js
// content.js
const root = document.documentElement;
function apply(projectKey, color) {
  if (color) {
    root.dataset.pcProject = projectKey;
    root.style.setProperty("--pc-color", color);
  } else {
    delete root.dataset.pcProject;
    root.style.removeProperty("--pc-color");
  }
}
```

```css
/* project-colors.css */
:root[data-pc-project] [data-workspace-area="conversation"] {
  background: color-mix(in oklab, var(--pc-color) var(--pc-tint), transparent) !important;
}
```

## Design

- **Project identity:** the project's display name. The sidebar here is a
  flat list (no `[data-project-folder]` groups), the URL is
  `/<environmentId>/<threadId>` with no project in it, and the only project
  marker in the page is its name: the header button
  `aria-label="New thread in <name>"` and each sidebar row's
  `aria-label="<title>, <name>"`. Renaming a project drops its color.
- **Hooks (checked live, T3 0.1.17-nightly.20261214):**
  `[data-workspace-area="conversation"]`, `header[data-chat-header]`,
  `[data-chat-composer-surface]`, sidebar rows
  `[data-testid="sidebar-row-card"][aria-label]`.
- **Change detection:** one `MutationObserver` on `<body>`, coalesced to one
  update per animation frame.
- **Color resolution:** local pick, else `defaults.json`, else none.
  Reset deletes the local pick, so the repo default shows again.
- **Picker:** a 14 px swatch injected after the project name in the chat
  header, backed by a hidden native `<input type="color">`. Saved on change;
  Alt+click resets to the repo default.
- **Live CSS:** `content.js` fetches `project-colors.css` from the extension
  and injects it as a `<style>`, so a CSS edit needs only a page reload.
- **Broken-hook warning:** if any expected hook is missing 5 s after load, log one `console.warn` naming the
  missing ones, so a T3 update that renames them is visible.
  Hooks checked: conversation area, chat header, composer surface, sidebar rows.
- **Sidebar edge:** no hard line between thread list and chat. The list's color
  fades into the chat over 160 px, behind the text. When the list collapses the
  fade follows T3's own slide (Settings > Appearance >
  Interface > Advanced > Panel animations).
- **Thread animations:** each sidebar row also gets its status kind, section
  and one-off cues as attributes, animated in CSS. See
  `docs/spec-t3code-thread-animations.md`.
- **Integrator pet:** in a sidebar grouped by project, the integrator's thread
  leaves the list and shows as the dashboard's octopus on its project's line:
  pose and one word, the topic in the tooltip, a click opens the thread. On
  hover (always, on touch screens) a dashboard icon replaces the word and opens
  the integrator's page at the address that answered. The
  state comes from `/api/state` on `http://127.0.0.1:4780` every 3 s, and on
  `https://nixos-wsl.tail6c627.ts.net:4780` (Tailscale, for T3 opened on another
  computer) every 15 s, while the tab is
  visible; only the thread's id and link, the state and the topic title are kept. T3's row
  tells which project it belongs to; that is remembered in
  `chrome.storage.local`, so a closed folder shows the pet too. A thread the
  user pinned or settled, a flat sidebar, or no integrator: T3's row stays as it is.

## Testing Strategy

- **Unit (`node --test`):** `colors.js`: pick beats default; Reset falls back
  to default; invalid hex rejected; unknown project → none; tint clamped 0–40 (default 9).
- **Manual (live app):** run the success criteria below in
  `https://app.t3.codes`, light and dark mode, with at least two projects.
- No DOM test harness: the DOM is T3's and changes nightly; the
  broken-hook warning covers that instead.

## Boundaries

- **Always:** keep picks in `chrome.storage.local` only; keep every T3
  selector in one constant block at the top of `content.js`; run the unit
  tests before asking to commit.
- **Ask first:** adding a dependency or build step; widening matches beyond
  `app.t3.codes` and the local server on port 3773; touching `modules/home/t3code.nix` beyond a comment;
  committing (core git rules apply).
- **Never:** call T3's server or APIs; read or send thread content; request
  host permissions beyond `app.t3.codes`, `localhost`/`127.0.0.1:3773` and,
  read-only, the integrator on `127.0.0.1:4780` (approved 2026-12-28) and on nixos-wsl over Tailscale (approved 2026-12-31); touch the existing `tasks/plan.md`
  and `tasks/todo.md` (they belong to other work in progress).

## Success Criteria

1. With the extension loaded, the chat header shows a swatch next to the
   project name; choosing `#22c55e` recolors the main panel, header line and cards within 1 s.
2. Opening a thread of another project switches the tint, or clears it if
   that project has no color, within 1 s and without a page reload.
3. A project listed in `defaults.json` shows its color with no local pick;
   Alt+click on a picked project's swatch brings the default back.
4. Picks survive a Chrome restart; `defaults.json` is unchanged by picking.
5. Text stays readable in light and dark mode at the default tint (9 %;
   dark mode mixes in about twice as much, since near-black hides color).
6. Editing `project-colors.css` shows after a page reload; editing a JS file
   shows after Alt+Shift+R. No rebuild in either case.
7. `node --test` passes.
8. Removing the extension restores stock T3 Code with nothing left behind.

## Out of Scope (Deferred)

- Desktop app and mobile: no extension support.
- Syncing picks across machines: picks are meant to stay local.
- Per-area colors or per-area tint strength: one color and one tint in V1.
- Seeding defaults from T3's project icon color: needs a hook not yet found.

## Resolved Questions

1. `projectKey` is not in the page (flat sidebar, no project in the URL);
   the project name is used instead, so a rename drops the color.
2. Hooks confirmed in the live DOM (see Design).
3. `defaults.json` starts with an empty `projects` map (autopilot assumption).
