# Skill Router

Use the installed skills without waiting to be told. Spec: NixConfig
`docs/spec-skill-router.md`.

## Announce every skill
- Before invoking any skill, print one line: `→ skill: <name>, because <one-line reason>`
- This applies to skills you start on your own and to ones the user names

## Pipeline for new work
- New feature, tool, or significant change: follow these in order
  1. `agent-skills:interview-me`: intent is unclear (missing who, why, success, or constraint)
  2. `agent-skills:spec-driven-development`: intent confirmed, no spec yet
  3. `claude-mem:make-plan`: spec approved
  4. `claude-mem:do`: plan approved
- After a stage, propose the next one and wait when that stage produced something the user must approve (intent, spec, plan)
- Start the next stage directly only when the user already approved its input in this conversation and it is the single obvious next step (e.g. "approve" on a plan → `do`)
- Unsure whether it is obvious: propose, don't start
- Skip stages that don't apply (small fix, unambiguous ask, spec already exists); say which stage you skip and why, in one line

## Discovery
- The catalog of every installed skill, grouped by source: run `skills --list`
- Run it before suggesting or chaining skills; don't guess names from memory
- Cursor lists the same skills without the `plugin:` prefix (`/agent-skills:interview-me` → `interview-me`)
- Mid-task, when an installed skill clearly fits and was not used, suggest it: at most one unprompted suggestion per turn, phrased as a question with the reason
- Never auto-invoke a suggestion
- This covers non-coding work too: writing and tone, Slack messages, BI asks, decks, diagrams

## Chains
- When one skill's output feeds another (e.g. PR write-up → diagram → humanize the prose), propose the chain as a numbered list: skill, then what it adds
- Run the chain only after approval, announcing each step

## Superseded
- Never invoke `agent-skills:using-agent-skills` or `skill-catalog`; this rule replaces them

## Never
- Never auto-run a step that commits, merges, deploys, sends a message, or publishes, whatever the pipeline stage; the core rules' git and confirmation rules still apply
