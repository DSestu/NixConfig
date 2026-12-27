# Product

<!-- impeccable:product-schema 1 -->

## Platform

adaptive

## Users
One person (David) on his own KDE Plasma 6 desktops (Kali laptop, NixOS desktop). He juggles several work projects at once, each a Plasma activity with its own 3×3 grid of virtual desktops, and wants to jump between them, organise windows across them and create new ones without losing flow.

## Product Purpose
NixConfig declares his machines. The surface in focus is the **project board**: a full-screen KWin overlay (Meta+A / Meta+Space) that shows every project and its desktops with live window thumbnails. From it he switches, creates, renames and deletes projects, and drags a window onto one or several projects. Success: open, see, act and close in a couple of seconds, mostly from the keyboard.

## Positioning
Grid View (Meta+Tab) shows one project's desktops. The board shows them all, across projects, and lets a window live in several projects at once.

## Operating Context
- Opened dozens of times a day, over whatever is on screen. Single 2880×1800 laptop panel at 2× scale, sometimes an external monitor. The Plasma theme is dark with a red accent.
- KWin declarative effect (QML `SceneEffect`). The building blocks are `WindowThumbnail`, `DesktopBackground` and Kirigami controls. There is no web runtime, so mockups are comps and the build is QML.
- Opening and closing zoom like Grid View (~300 ms, OutCubic).

## Capabilities and Constraints
- Projects: switch, create (type a name), rename (F2), delete (Del, asks where the windows go).
- Every desktop of every project shows live thumbnails. A window can be in several projects. Dragging sweeps projects to add them, Alt moves instead, Esc cancels, and Ctrl+Z undoes.
- Keyboard first: search is focused on open, ↑/↓ choose a project, Enter goes there, Tab reaches the window panel.
- The board may use its own calm accent instead of the theme's red (confirmed 2026-12-07).

## Product Principles
- Glanceable in under a second: the content is the windows.
- Every action has a key; the mouse is there for drag and drop.
- Feel native to Plasma: depth over a blurred desktop, no debug-style frames.
- Never lose a window: every change can be undone while the board is open.

## Accessibility & Inclusion
Full keyboard operation, visible focus, accessible names on controls, and text contrast of at least 4.5:1 over the dimmed backdrop.
