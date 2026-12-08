# PR bodies on GitHub

For "document my PRs / my stack": write each PR's description so a reviewer opening that one PR knows what it changes, where it sits in the stack, and what to look at. If the user normally keeps PRs title-only, this mode is the exception they asked for; use it only when they ask for PR documentation. A `gh stack submit --auto` run copies commit messages into bodies; when this mode is used, the body written here replaces that.

## Diagrams on GitHub

Use the rendered PNG impact diagram from step 4 (house skin), never a mermaid block (user correction, 2026-11-30). GitHub has no CLI or API upload for images in PR descriptions: their `https://github.com/user-attachments/assets/<id>` URLs are created only by drag-and-drop in the browser.

1. Draw the impact diagram as usual. One stack-level PNG can serve every PR, since it carries PR numbers on its nodes.
2. Under `### Impact`, write the placeholder `<!-- impact diagram: drag <png path> here -->`.
3. After posting, ask the user to edit one PR in the browser and drag the PNG onto the placeholder.
4. Read that PR's body back (`gh pr view <n> --json body --jq .body`), take its `<img … src="https://github.com/user-attachments/assets/…">` tag, and put it in the other PRs' bodies with `gh pr edit`.

## Body template

```markdown
<What the PR does and why, 1 to 3 sentences, from the commit messages and diff.>

### Changes
- <unit>: <what changes>, `<path>`
- ...

### Impact
<!-- impact diagram: drag <png path> here -->

### Review focus
- <shared code whose other callers must keep working, with how they're protected (defaults, flags)>
- <risky parts: writes to production, external systems, migrations, guards>
- <what is not tested>

### Stack
1. #101 feat(partner): add the partner DWH schema
2. **#102 feat(partner): load contacts of the partner's EU CRM** ← this PR
3. #103 ...

Design doc: <Notion link, if any>
```

Drop "Stack" for a single PR and "Review focus" bullets that would be empty. Same writing rules as the doc: plain, sourced, no em dashes, no invented facts.

## Publishing

1. Write every body to `<out-dir>/pr-<n>-body.md`.
2. Show the user the bodies (or the first one plus a list) and ask before posting: editing PR descriptions is visible to the whole team.
3. Post with `gh pr edit <n> --body-file <out-dir>/pr-<n>-body.md`.
4. Check one posted body: `gh pr view <n> --json body --jq .body | head`. Then ask the user to drag the PNG in (see Diagrams on GitHub) and copy its image tag to the other PRs.
