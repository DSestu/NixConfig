---
name: sestu-bi-card
description: Write or rewrite a Notion ticket card (a page in the team's task or roadmap database) in the house card format, Root issue / Cause / Consequence / Mitigation, short, with every claim quantified from the production data warehouse, dated, and sourced to the code. Works with or without PRs. Use whenever the user asks to write, rewrite, clean up, simplify or "make clearer" a Notion card or ticket, to document a data problem (duplicates, missing syncs, wrong metrics) as a card, when a card is "too complicated", or when sestu-bi-inbox or sestu-pr-stack-rfc need a ticket body beyond a one-line request.
---

# Ticket card

A card tells a reader in one read what is wrong, why, what it costs and how we fix it, with numbers. It is not a design document: the long RFC skeleton (Problem / Key considerations / Solution / Impact / Plan) is for the RFC database, written by `sestu-pr-stack-rfc` when asked for an RFC.

## Inputs

- A Notion card URL to rewrite, or a subject to write a new card about. The ticket database (its `collection://` URL) comes from the card's parent, the project's CLAUDE.md or memory, or a `notion-search`.
- Optional: PRs, a Slack thread, related cards.

## Workflow

1. **Read.** Fetch the card and every card it mentions. Keep the facts they hold (Slack links, examples, counts, who waits on what), drop the rest.
2. **Prove the cause in code.** Find the file that makes the problem happen: the pipeline code that loads, transforms or pushes the data, or the source application's code for business rules (the project's CLAUDE.md or rules say where it lives). Cite it as `path/file.sql`. Anything not proven by code or data is marked "(inferred)".
3. **Count.** Re-run every number on the production warehouse through the read-only database MCP (tools named like `execute_sql_<db>_<env>`). Queries time out fast: prefer the modelled tables over JSON extraction on raw tables. Old numbers you could not re-run keep their date in brackets ("12,400 (Nov 12)").
4. **Write** the skeleton below. Target: one screen per section, no section longer than its table plus three bullets.
5. **Publish** with `notion-update-page` `replace_content` (new card: `notion-create-pages` in the data source). Keep existing images (`notion-file-block://...` sources) and mentions as fetched. Apply directly, no draft-and-ask.
6. **Sibling cards.** If a mentioned card quotes the same numbers, check they still agree and offer to rewrite it the same way.

## Skeleton

```
<callout icon="💡" color="gray_bg">
<Where it was found, with link>. <Code status: no change / no PR yet / PR links>. <Blocked by mention, if any>. Counts from <database> on <YYYY-MM-DD>.
</callout>

# <span color="green">1. Root issue</span>
<What is wrong, with the count.> 
**How we know <X>:** <the exact detection rule: columns compared, normalisation, what is not checked>.
<One concrete example with ids.>

# <span color="green">2. Cause</span>
- <Mechanism, cited to the file that proves it.>
- <Next link of the chain> (inferred)

# <span color="green">3. Consequence</span>
| Measure | Count |
| --- | --- |
| <population> | <n> |
| <affected> | <n> (<%>) |
- <What breaks for which team, one line each.>

# <span color="green">4. Mitigation</span>
**Fix:** <what changes, file or tool names>.
<Split table when the population needs different actions: | Case | Count | Action |>
**<Ordering constraint>:** <why, with its number: "52% would be rejected, the job fails under 50%">.
**Risks to check first:** <only untested behaviour that could hurt, testable on one record>.
**Steps**
- [ ] <one action per line; code steps end with their PR link>
Out of scope: <mentions of the cards that cover it>.

```

End with a collapsed `<toggle>` holding the SQL that produced the counts: title (`Selection query (<database>)`) on its first line, a blank line, then the code block.

Drop any part with nothing true to put in it. A card with PRs keeps the same four sections: the diagram, if any, goes at the top of Mitigation, and each code step carries its PR link.

## Voice

- Numbers carry the argument: every claim that can be counted is counted, and the population it is a share of is named.
- Plain sentences, no em dashes, sentence case, `code` for files, tables, columns.
- No code walkthroughs, constraint inventories or "key considerations" lists. A finding that matters goes in one line where it changes a decision (usually Mitigation); the rest is dropped.
- Notion markup: write `<toggle>` (not `<details>`); escape `_` in plain text (`my\_table`); mentions as `<mention url="...">`.
