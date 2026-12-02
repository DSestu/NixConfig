# Spec: skill router — V1

Status: **APPROVED** 2026-12-02, planning next
Intent: `docs/intent/skill-router.md`
Scope: `modules/home/dev/agent-sources.nix`, `modules/home/dev/claude-code.nix`,
`modules/home/dev/cursor.nix`, `modules/home/dev/claude-files/rules/`.

## 1. Objective

An always-on router that makes Claude Code and Cursor use the installed
skills without the user naming them:

1. **Pipeline.** For new work, follow agent-skills:interview-me →
   agent-skills:spec-driven-development → claude-mem:make-plan → claude-mem:do
   (make-plan, because `do` executes make-plan's phase format). After each stage, propose the next one;
   start it directly only when it is obvious (see §4).
2. **Discovery.** Mid-task, suggest a relevant skill that was not invoked,
   including non-coding skills (davidify, sestu-bi-inbox, sencrop-presentation…).
3. **Chaining.** When one skill's output feeds another (e.g. sestu-pr-stack-rfc
   → diagram-design → humanizer), propose the chain as one plan.
4. **Transparency.** Every skill use is announced on its own line:
   `→ skill: <name>, because <one-line reason>`.

User: the repo owner, every project, Claude Code and Cursor.

## 2. Design

Two parts, both produced by Nix. Nothing is hand-maintained per skill.

| Part | What | Source of truth |
|---|---|---|
| Router rule | Behavior: pipeline, gates, discovery, chaining, announce line | `modules/home/dev/claude-files/rules/skill-router.md` (hand-written, ~60 lines) |
| Skill catalog | One line per skill: `name · source · description` | Generated at build time from every `SKILL.md` frontmatter in `sources.cursorSkillsTree` |

**Why `cursorSkillsTree`:** it is already the flattened set of every pinned
skill (skill repos, local skills, plugin skills, plugin-root skills). Reusing
it means a pin bump in `agent-sources.nix` regenerates the catalog with no
other edits.

**Catalog role.** Claude Code already lists skill names and descriptions every
session, so the catalog is not loaded into context. The rule tells the agent to
read it **on demand** in two cases: (a) before suggesting or chaining skills,
and (b) in Cursor, which has no native skill listing equivalent of the same form.
It is grouped by source (plugin / repo) so chains across plugins are visible.

### Wiring

- `agent-sources.nix`: add `skillCatalog`, a `runCommand` that walks
  `cursorSkillsTree/*/SKILL.md`, extracts `name` + `description` from the
  frontmatter (awk, as `cursor.nix` already does for i-have-adhd), and writes
  `skill-catalog.md`. Skills with no description are listed with
  `(no description)` so weak entries are visible, not dropped.
  The two meta-skills the router replaces, `using-agent-skills` (agent-skills
  plugin) and `skill-catalog` (refactoring-skills repo), are filtered out of
  the catalog by name.
- **Claude Code** (`claude-code.nix`):
  - Rule: lands automatically via the existing `.claude/rules` link.
  - Catalog: `home.file.".claude/skill-catalog.md".source = sources.skillCatalog`.
- **Cursor** (`cursor.nix`):
  - Rule: `.cursor/rules/skill-router.mdc` via the existing `mkRule`.
  - Catalog: `home.file.".cursor/skill-catalog.md".source = sources.skillCatalog`.

The rule refers to the catalog as `~/.claude/skill-catalog.md` or
`~/.cursor/skill-catalog.md`; one body works for both by naming both paths.

## 3. Commands

```
Eval catalog:   nix build .#homeConfigurations.<profile>.activationPackage   (via subagent)
Inspect:        cat ~/.claude/skill-catalog.md | head
Count check:    rg -c '^- ' ~/.claude/skill-catalog.md   vs   fd -d2 SKILL.md ~/.cursor/skills | wc -l
Apply:          home-manager switch --flake .#<profile>                       (via subagent)
```

## 4. Router rule: behavior contract

- **Announce:** before invoking any skill, print `→ skill: <name>, because <reason>`.
- **Pipeline gates.** Propose and wait (b) when the previous stage produced
  something the user must approve: an intent statement, a spec, a plan.
  Start immediately (a) only when the user already approved that stage's
  input in this conversation *and* the next stage is the single obvious one
  (e.g. plan approved → `do`). When unsure, propose.
- **Skip stages that don't apply.** Small or unambiguous tasks skip the
  pipeline; say which stage is skipped and why, in one line.
- **Discovery (proactive, revised 2026-12-02):** whenever the user brings up a
  subject, suggest up to 3 matching skills, each with the concrete thing it
  would do on that subject, as questions at the end of the reply. No repeats
  of declined suggestions. Never auto-invoke a suggestion.
- **Chains:** propose as a numbered list of skills with what each contributes;
  run after approval, announcing each step.
- **Autopilot (added 2026-12-02):** `autopilot` in a request (or `autopilot on`
  for the session) runs the whole pipeline without approval stops and ends with
  the full commit flow. Still stops for destructive actions, actions that reach
  other people, and costly-to-guess questions.
- **Superseded skills:** never invoke `agent-skills:using-agent-skills` or
  `skill-catalog`; the router replaces them.
- **Never** auto-run a step that commits, merges, deploys, sends a message or
  publishes, regardless of pipeline stage (core-rules still apply).

## 5. Code style

Follow `cursor.nix`'s existing `runCommand` + awk frontmatter pattern; no new
dependencies. Rule prose follows `core-rules.md`: short imperative bullets.

## 6. Testing

- **Build:** catalog derivation builds; line count equals the number of
  `SKILL.md` files in `cursorSkillsTree` (assert inside the `runCommand`, fail
  the build on mismatch).
- **Manual, Claude Code:** new session in any repo, ask "build me X" → agent
  announces `→ skill: agent-skills:interview-me, because …` without being told.
- **Manual, Cursor:** same prompt in cursor-agent → same announce line.
- **Manual, discovery:** mid-task on a SQL migration → agent suggests
  `database-review-patterns` or `migration-patterns`.

## 7. Boundaries

- Always: generate the catalog from pinned sources; land Claude + Cursor in the same change.
- Ask first: editing upstream skill descriptions (would mean patching pins); adding hooks.
- Never: hand-written per-skill routing tables; auto-running destructive steps.

## 8. Success criteria

1. `/spec`, `/plan`, `/do` no longer need typing for a new feature: the agent proposes each.
2. Every skill invocation in a session is preceded by an announce line.
3. Bumping any pin in `agent-sources.nix` changes `skill-catalog.md` with no other edit.
4. Claude Code and Cursor get the same rule body and the same catalog.

## 9. Out of scope (deferred)

- Usage telemetry ("which skills I never use"): needs session-log parsing, V2.
- Rewriting weak upstream descriptions: the catalog flags them; fixing is separate.
- Skills not managed by Nix (claude.ai built-ins like `dataviz`, `anthropic-skills:*`):
  Claude already sees them natively; not in the catalog.

- Removing `using-agent-skills` / `skill-catalog` from the skill listings
  themselves: `using-agent-skills` ships inside the agent-skills plugin, so
  dropping it means patching the pinned plugin. V1 supersedes them by rule only.

## 10. Decisions (resolved open questions)

0. **Catalog = `skills --list`** (planning, 2026-12-02). The uncommitted
   `skill-browser` tool already prints every skill grouped by source from the
   build-time `~/.claude/skill-groups.json`, with a real YAML parser. It
   replaces the `skillCatalog` derivation in §2; superseded skills are banned
   by the rule only. See `docs/plan-skill-router.md`.

1. Plan stage uses `claude-mem:make-plan` (pairs with `claude-mem:do`).
2. The router replaces `using-agent-skills` and `skill-catalog`: excluded from
   the catalog and banned by the rule.
