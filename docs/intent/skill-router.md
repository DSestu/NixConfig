# Intent: skill router

Confirmed 2026-12-02 via `interview-me`.

- **Outcome:** One always-on "skill router" that runs the pipeline
  (interview → spec → plan → do), proposes the next stage, and starts it on
  its own when the next stage is obvious. It also suggests and chains skills
  that have been forgotten, for coding and non-coding work (Slack, BI, decks).
- **User:** David, across every project, in Claude Code and Cursor.
- **Why now:** The same 4 skills are started by hand every time, and most of
  the 150+ installed skills go unused.
- **Success:** Every skill use is announced as `→ skill: <name>, because
  <why>`; `/spec`, `/plan`, `/do` no longer need typing; forgotten skills
  show up when they're relevant.
- **Constraint:** Maintained in Nix: the rules live in a router skill or
  rule, and a catalog is generated at build time from each skill's
  `SKILL.md` frontmatter, so bumping a pin in `agent-sources.nix` updates it
  with no hand edits. The same change lands for Cursor (repo parity rule).
- **Out of scope:** Hand-written routing tables; rewriting upstream skills;
  running destructive steps (commit, merge, deploy) without approval.
