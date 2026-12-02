# Plan: skill router — V1

Spec: `docs/spec-skill-router.md` (approved 2026-12-02)
Intent: `docs/intent/skill-router.md`

## Primary goal

In any project, in Claude Code or Cursor, the agent walks new work through
interview → spec → make-plan → do on its own (proposing each step, starting it
when obvious), suggests skills the user forgot they have, and prints
`→ skill: <name>, because <why>` before every skill it uses.

## Phase 0: Documentation discovery (done)

> **How this serves the primary goal:** the router can only point at skills
> that really exist under the names the agent can invoke; this pins those facts.

Findings (all read in this session):

- **Catalog already exists (uncommitted WIP).** `modules/home/dev/skill-browser/`
  builds the `skills` binary. `skills --list` (`main.go`) prints every skill
  grouped by source with its invoke name (`/plugin:skill` for plugins), reading
  `~/.claude/skill-groups.json`, which `agent-sources.nix` `skillGroups`
  generates at build time from the pins. It parses frontmatter with
  `gopkg.in/yaml.v3`, with a fallback for invalid YAML (`catalog.go`
  `splitFrontmatter`). It also lists hand-written and claude.ai-synced skills.
  → **Spec change:** no separate Nix catalog derivation. A pin bump still
  regenerates the index with no hand edits (spec success criterion 3 holds).
- **Claude Code rules:** `claude-code.nix` links `./claude-files/rules` as
  `~/.claude/rules`; every `.md` in it is always loaded. A new file there needs
  no Nix change.
- **Cursor rules:** `cursor.nix` `mkRule description file` wraps a file as an
  `alwaysApply: true` `.mdc`; `core-rules.mdc` is the example to copy.
- **`skills` on PATH for both agents:** added to `home.packages` in
  `claude-code.nix`, so the same user profile serves Cursor.
- **Pipeline skills:** `agent-skills:interview-me`,
  `agent-skills:spec-driven-development`, `claude-mem:make-plan`,
  `claude-mem:do` (in Cursor: flat names `interview-me`, `spec-driven-development`,
  `make-plan`, `do`; all present in `~/.cursor/skills`).
- **Superseded:** `agent-skills:using-agent-skills` (plugin) and `skill-catalog`
  (refactoring-skills repo).

Anti-patterns: do not add a second catalog generator; do not hand-list skills
in the rule (the rule names only the 4 pipeline skills and the 2 superseded ones).

## Phase 1: Router rule (Claude Code)

> **How this serves the primary goal:** this file is the behavior: pipeline
> gates, discovery, chaining, the announce line. Claude Code loads it every session.

**Implement:** create `modules/home/dev/claude-files/rules/skill-router.md`
(about 60 lines), in the style of `core-rules.md` (short imperative bullets
under `##` headings). Sections, copied from spec §4:

1. **Announce:** `→ skill: <name>, because <reason>` before every skill invocation.
2. **Pipeline:** the 4 skills above, in order. Propose and wait when the last
   stage produced something to approve; start directly only when the user
   approved that input in this conversation and the next stage is the single
   obvious one. Small or unambiguous tasks skip the pipeline, with a one-line note.
3. **Discovery:** before suggesting or chaining, run `skills --list` (the
   catalog; Cursor uses the names without the `/plugin:` prefix). At most one
   unprompted suggestion per turn, asked as a question, never auto-invoked.
   Covers non-coding work (writing, BI, decks) too.
4. **Chains:** a numbered list of skills with what each adds; run after approval,
   announcing each step.
5. **Superseded:** never invoke `using-agent-skills` or `skill-catalog`.
6. **Never** auto-run commit, merge, deploy, send or publish steps.

**Verify:** `wc -l` under ~80 lines; no skill names besides the 6 listed
(`rg -o '[a-z-]+:[a-z-]+'` review).

## Phase 2: Cursor mirror

> **How this serves the primary goal:** the user works in Cursor too; the
> repo's parity rule requires the same behavior there.

**Implement:** in `modules/home/dev/cursor.nix` `home.file`, add next to
`core-rules.mdc`:

```nix
".cursor/rules/skill-router.mdc" =
  mkRule "Skill router: pipeline, skill discovery, announce each skill"
  ./claude-files/rules/skill-router.md;
```

**Verify:** `nix eval` of the home config's
`home.file.".cursor/rules/skill-router.mdc".text` starts with the
`alwaysApply: true` frontmatter.

## Phase 3: Verification

> **How this serves the primary goal:** proves both agents load the rule and
> can reach the catalog before anything is committed.

1. Build the home config **via a subagent** (repo rule): home-manager build for
   the Kali profile succeeds. This also builds the uncommitted `skills` WIP.
2. After switch: `ls ~/.claude/rules/skill-router.md ~/.cursor/rules/skill-router.mdc`;
   `skills --list | head` shows grouped skills.
3. Manual, Claude Code: new session, "build me a CLI that X" → first line is
   `→ skill: agent-skills:interview-me, because …`.
4. Manual, Cursor: same prompt in cursor-agent → same announce line.
5. Manual, discovery: mid-task on a SQL migration → one suggestion such as
   `migration-patterns`, as a question.

## Dependency

The router depends on the uncommitted `skill-browser` WIP
(`skill-browser/`, `skillGroups` in `agent-sources.nix`, `claude-code.nix`
package + `skill-groups.json`). Land that first, or in the same PR.
