# The kit

`@intra/ui` in Blood: the theme and the pieces. How a screen is written: `../README.md`. Pictures of every piece:
`./dev ui <sheet>`, a window that takes every save in; `--picture <file.png>` for its picture.

## Where each thing is said once

- **arene is the source** (`DESIGN.md`, section 0). Its colours: `arene.blood`; its corners, room, type and times: `theme.blood`, `hub/theme-defaults.json`, `motion.blood`. `arene_tests.blood` compares all of it with arene's own files, in `~/Development/intra/refs/arene` or `INTRA_ARENE`; what we leave out is listed there.
- What Appearance moves of them: `derive.blood`. At the defaults every value is arene's own.
- The person's Appearance choices: `Look.read` takes what the hub's `theme.get` answers, `Look.theme` gives the theme for the mode.
- Hover, held and off: `Theme.live` in `states.blood`; the lit line of whatever floats: `Theme.lit`, or `Theme.line` for one a screen draws. A piece says what kind it is, never a colour for a state.
- Fills, edges and shadows of a surface: `Depth` in `depth.blood`, and `Theme.key`, `well_key` and `solid` for a thing to press, the one a groove holds up, and the main action.
- How a menu, a dialog, a sheet, a thumb and a knob move, and how long each takes: `motion.blood`. What a key does is there at once. A screen says nothing of it.
- A control near a float's edge has corners that follow the float's: `Cx.corner` in `float.blood`.

## arene's set, and ours

A file here with the name of one in arene's `packages/ui/src/base` is that component. `ui/gallery/demo_<name>.blood` holds arene's own
demos of it, and `scripts/arene/pairs.sh` puts each beside arene's picture. A change to a component starts there.

- **Left out**, because the job already has one source here: `questionnaire` (the composer's question drawer, `composer/asks_view.blood`), `trace`
  (`step.blood`), `resizable` (the panels' edge, `ui/shell/sizer.blood`), and `sidebar`'s frame (`ui/shell`). No screen has the job of `carousel`;
  the PR of the first that does brings it. `image-zoom`'s is `zoom.blood`: a picture seen closer in the viewer, and a diagram in the Preview tab.
- **Ours, made of its tokens:** the sidebar's rows, tabs, tiles and groups; the address field and its list; the composer; the chat's
  steps, what a person said and what waits; the diff; a provider's mark; the bar over a selection; a picture afloat over
  a screen (`afloat`) and an agent's pointer on it (`agent_pointer`).
- **In both**, arene's part inside ours: a sent file is an `attachment`, a reply's code has `code_block`'s measures, the way back down a chat is
  `message_scroller`'s.

A screen that needs a job of this list calls the component. It never draws it by hand.
