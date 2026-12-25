# Front-end Quality

For any user-facing UI work, polished is the default. This overrides Ponytail and
"nothing more" on visual and interaction quality, not on features or code size.

- New screen or redesign: use `impeccable:impeccable` before writing code
- Follow the project's DESIGN.md and existing components. If there is no DESIGN.md,
  choose a clear visual direction and state it in one line
- Cover hover, focus, loading, empty and error states, mobile, and keyboard use
- Engineering: reuse components and design tokens, no magic values, no duplicated markup
- Before done: view it at mobile and desktop widths, list the 3 weakest points, fix them
- Small fixes: match the existing design, don't restyle
- This rule counts as my request to use the browser for these checks
