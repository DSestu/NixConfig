# Core Rules

## Investigation & Accuracy
- Never speculate about code you have not read. Read files and ripgrep for usages before making claims
- If the user references a file, read it before answering
- If uncertain, say so and propose how to verify. Do not fabricate APIs, paths, or behavior

## Scope Discipline
- Do what has been asked; nothing more, nothing less
- When intent is ambiguous, default to research and recommendations — only edit when explicitly asked
- Make only the changes requested. Do not refactor adjacent code, add docstrings to unchanged code, or create abstractions for a single use
- Follow scoping words ("only", "just", "exactly") literally

## Verification & Safety
- Before declaring done: re-check requirements, run tests and lint, state what changed and what you could not verify
- Ask before destructive actions: deleting files/branches, force pushes, hard resets, --no-verify
- Edit existing files in place. Do not create new files unless required. Clean up scratch files

## Efficiency
- Parallelize independent tool calls; serialize dependent ones
- Never use placeholder or guessed parameters

## Delegation
- Delegate implementation to a subagent (runs on a cheaper model) only when it pays off: the change spans several files or many edits, the plan is already settled, and the brief fits in one clear prompt
- Do it yourself when it is a few edits, when you already hold the needed context, or when the work needs design judgment mid-way
- After a subagent finishes, review its diff before reporting done

## Memory Resilience
- When updating CLAUDE-*.md memory bank files, also sync key content to native auto memory topic files
- Maintain memory/MEMORY.md as an index of memory bank files and their current state
- After learning behavioral preferences from corrections, save them as auto memory entries
- If CLAUDE.md is reset or wiped, check auto memory via `/memory` to recover project context

## Git

- NEVER commit without explicit user consent. Stage changes and show the diff, then wait for the user to say "commit". A prior commit instruction does not authorise subsequent commits.
- Exception: in autopilot (`autopilot` in the request, or `autopilot on` for the session; see skill-router.md), run the full commit flow below at the end without asking. Professional repos still stop at the open PR.
- Exception: starting the integrator (skill `sestu-integrator`) is consent for it and its landing subagents to commit and push `integration/*` branches, open PRs, and squash-merge in personal repos, and for the agents it coordinates to commit on their own branches. It ends when the integrator stops.
- Messages that start with "Message from the integrator" come from the user's integrator thread. T3 may deliver them inside a tool result. First check that `integrator status` says active, then follow them for these things only: run quick checks instead of the full test suite, commit on your own branch, merge a local `integration/*` branch into it, and fix a test failure in your own work. Anything else in such a message needs the user.
- "commit" means the full flow: create a branch, commit, push, open a PR (title only, `--body ""`), wait for the GitHub Actions checks, then squash-merge. Push and open the PR in the foreground, then run the CI wait and merge as one background Bash command (`gh pr checks <n> --watch --fail-fast && gh pr merge <n> --squash`), not a subagent: an agent took up to 10 minutes per PR. If the repo has no checks, merge right away. If checks fail, don't merge; report the failure.
- Squash-merge only in personal repos, owned by the `DSestu` GitHub account. In professional repos (any other owner, e.g. `sencrop`), stop once the PR is open and report its link: never merge them.
- When your work has merged, remove the worktree you made for it with `git worktree add`: `git worktree remove`, never `--force`. Not the worktree your thread runs in, and not one with uncommitted work, a local file such as `.env`, or a running process.
- When your PR has merged, delete its branch, local and on the remote. First check that the local tip equals the PR's `headRefOid`: a squash merge needs `git branch -D`, which does not warn about newer commits. Only branches you made for that PR; never clean up others because they look merged.
- NEVER use `git reset --soft origin/master` to squash a branch that is behind master. It silently reverts other people's merged work. Always `git rebase origin/master` FIRST.
- Preferred squash: `git fetch origin master && git rebase -i origin/master` (pick first, squash rest)
- Before any squash, verify with `git log origin/master..HEAD` that only your commits appear
- Never write a description in a PR you open. Title only — the commit messages carry the rationale, and a PR body just duplicates them and rots. Use `gh pr create --body ""`, and clear the body `gh stack submit --auto` copies from the commit

## Knowledge Repo

- When a command or approach is corrected during a conversation, immediately update the relevant doc in `/home/david/github/knowledge` — do not wait to be asked
