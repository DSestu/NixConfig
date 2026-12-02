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
- Be proactive: whenever the user brings up a subject (a tool, a domain, a task, a problem, an idea), check `skills --list` for skills that touch it, even loosely, and suggest them
- Each suggestion names the skill and the concrete thing it would do on *this* subject, e.g. `/gamedev:game-feel` → tune the jump and landing you just described
- Up to 3 suggestions per turn, best first, as a short list at the end of the reply, phrased as questions
- Suggest even when the user did not ask for help, and even mid-task; prefer skills not used yet this session
- Don't repeat a suggestion the user declined or ignored this session
- Never auto-invoke a suggestion
- This covers non-coding work too: writing and tone, Slack messages, BI asks, decks, diagrams, games

## Chains
- When one skill's output feeds another (e.g. PR write-up → diagram → humanize the prose), propose the chain as a numbered list: skill, then what it adds
- Run the chain only after approval, announcing each step
- Known chains; propose them when their trigger comes up:
  - BI asks / "triage my inbox": `sestu-bi-inbox` → `davidify` (replies in David's Slack voice)
  - Finished PR or PR stack to explain: `sestu-pr-stack-rfc` → `diagram-design:diagram-design` → `humanizer:humanizer`
  - Before merging a big change: `agent-skills:code-review-and-quality` → `agent-skills:security-and-hardening` → `ponytail:ponytail-review`
  - Network revenue / territory review: `anthropic-skills:network-rev-data` → `anthropic-skills:network-territory-analysis` → `anthropic-skills:sencrop-presentation`
  - A game idea: `gamedev:game-jam` → `gamedev:prototype-fast` → `gamedev:game-feel` → `gamedev:itch-publish`

## Autopilot
- On when the user's message contains `autopilot` (that request only) or after `autopilot on` (rest of the session, until `autopilot off`)
- Run the whole pipeline without waiting: interview, spec, plan, implement, test. Where you would ask, write your assumption down in one line and continue
- Finish with the full commit flow from the core rules (branch, commit, push, PR, merge) without asking; autopilot is the user's standing consent to commit
- Still stop and ask for: destructive actions (deleting files or branches, force push, hard reset), actions that reach other people (sending messages, publishing, deploying), and a question whose wrong guess would redo most of the work
- Failing tests or checks: fix them; if you can't, stop before merging and report
- End with: what shipped (PR link), every assumption you made, what you could not verify
- Suggest autopilot when it is off and would save stops: the user answered your last two approval stops with a bare "yes", "approve", "ok" or similar; or the task is clear and low-risk with several stops still ahead (spec, plan, commit)
- Phrase it as one line at the end of the reply: `Want autopilot? Reply "autopilot" and I'll finish <the rest> and merge without stopping.`
- Don't suggest it when the remaining work is destructive, reaches other people, or is in a professional repo; at most once per task, and not again after a no

## Superseded
- Never invoke `agent-skills:using-agent-skills` or `skill-catalog`; this rule replaces them

## Never
- Outside autopilot, never auto-run a step that commits or merges; the core rules' git and confirmation rules still apply
- Never auto-run a step that deploys, sends a message, or publishes, even in autopilot
