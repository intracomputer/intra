# The story file

A story says what is there (`given`), what the person does (`when`) and what they then see and what reached
the hub (`then`). It finds things as a person does, by role and label; never internal state, no sleeps, no
retries. `scripts/blood.sh stories ui <words>` plays them (README.md); a step the Blood runner does not know
fails its file. Files: `plugins/*/house/stories/*.json`.

A `press` leaves the keys where they are, `focus` moves them as Tab does. A step refuses a key that names two
live things. A route a story leaves out answers with its contract's example.

```json
{
  "given": {
    "size": [1200, 800],
    "hub": {
      "browser.tabs": { "events": [{ "event": "snapshot", "data": {} }] }
    }
  },
  "stories": [
    {
      "name": "New tab opens a blank tab",
      "given": { "hub": { "browser.open": { "ok": true } } },
      "when": [{ "press": { "role": "button", "label": "New tab" } }],
      "then": [{ "sent": "browser.open", "input": { "url": "about:blank" } }],
      "and": [
        {
          "when": [{ "key": "Escape" }],
          "then": [{ "doesntSee": { "role": "textbox" } }]
        }
      ]
    }
  ]
}
```

`given` (file-wide, merged under each story's own; `hub` merges per route): `use` (named givens, below),
`size`, `hub` (as below: answers, `{"events": [...]}` streams, `{"error": ...}`, `$FIXTURE/<file>`
expanding anywhere in the fixture, markdown text included), `seam`
(a contract state, below), `window` (true: the whole window, with the sidebar's search and both plug-ins), `panel` (sidebar width), `rightPanel` (the right panel is open from the start, this wide; not said, or 0: it is shut),
`budgetMs`/`budgetHatch` (the frame budget, below). A `given` may also be a list of named givens (and
override objects), e.g. `"given": ["browser:tabs-example", "code:threads-one"]`. Named givens are
deterministic synthetic generators (same field shapes as the twin's hub data, never owner data):
`browser:tabs-example`, `browser:tabs-example-intra`, `browser:tabs-blank`, `browser:real-size`
(3,000 tabs, the hub's 60x12 bookmark window, 240 folder open states, tab groups with their tab ids,
500 custom tab titles, Spaces, profile pins and imported extensions: the Browser's startup world at
the size the twin measured, #527; it seeds `data.list` under `"plugin": "browser"`, the store the
House reads, so folder keys match the tree's folder ids and a story can close one through an
`entry.set` and see its rows leave), `code:threads-empty`,
`code:threads-one`, `code:threads-two`, `code:threads-real-size` (6000 threads over 12 projects, the
real-size sidebar the strict 250 ms story slice must hold), `code:follow-fixed`, `code:follow-login`,
`code:follow-empty`;
an explicit `hub` answer overrides the named route.

A story holds on every system. `{machine}` and `{files}` in it are the screens' words for this system's computer and its
file manager ("This {machine}", "Show in {files}"). Where a screen does something else off the Mac, `{"$mac": …, "$elsewhere": …}`
stands for the one of the two that holds, anywhere a value does; in an array, an array is spliced, so `"$elsewhere": []` drops
a step. No story is switched off for a system's words.

Many like items are written once, never spelled out: in any array of a story file or a House test,
`{"$repeat": 300, "of": x}` stands for 300 copies of `x`, spliced where it stood (`of` may be a
list, spliced whole each turn). `i` counts from 0 (`"from": 1` starts later; `"as": "j"` names an
inner loop, which still sees the outer ones). In `of`'s strings, `{i}` is the count; `{i*10+1}`,
`{i/6%24}` apply `* / % + -` left to right, with whole numbers or outer names (`{i*50+j}`); `{i:3}`
pads with zeros; `{2026-01-31+i}` is that many days later; a string that is only `"#{i+1}"` is a
number. Text in braces that names no loop stays as written. A story or test file over 3,500 lines
fails `scripts/ui-guards.mjs`. An item that breaks the pattern (the one active tab) is written out
beside the repeat. The three browser tabs givens stub the Browser
House's own tab stream, `browser-native.tabs` (the person's half of the browser's routes), never
`browser.tabs`. `when` is a list of actions, `then` a list of outcomes,
and `and` more `when`/`then` phases in order. One key per entry, plus its arguments.

A locator is `{role, label, text, within, in, nth, key, disabled, selected, icon}`: `icon` matches what has that icon of the kit in it, by its name (`"arrowUp"`), `disabled: true` matches a control in its disabled state (the kit control's own, as a person sees it), `selected: true` one drawn selected (a lit row, a chosen tab, a header item declared `on: true`); `label` matches the accessible name (the label, else
the text inside) exactly and may hold `*`; `text` is contained in its text or label; `within` is another locator the element sits inside; `in` is `sidebar`,
`page`, `header`, `right panel` or `box` (the box of New tab); `nth` picks among several. `key` is refused on an element that has a role
or a name: it is for unnamed parts only. An action needs one match (the innermost when one holds another),
else it names the matches and asks for `within`. A string locator is a label.

| Action                                                                       | Does                                                                                                                                                                                                                                                                |
| ---------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `press: loc` (`cmd shift alt ctrl`, `button?: "middle"\|"right"`, `clicks?`) | a click at its centre (left by default; middle closes a tab, right opens a context menu); `clicks: 2` or `3` is that many at once                                                                                                                                   |
| `type: text`, `into?: loc`                                                   | clicks `into`, moves the caret to the end, commits `text`                                                                                                                                                                                                           |
| `key: name` (`cmd shift alt ctrl`, `times`)                                  | key presses (`"Enter"`, `"ArrowDown"`, `"a"`, `"F12"`)                                                                                                                                                                                                              |
| `focus: loc`                                                                 | focuses it as Tab reaching it does (ring shown), so the next key reaches it as the focused control                                                                                                                                                                  |
| `drag: loc`, `by: [dx, dy]` or `to: loc`                                     | down, eased moves, up (`from: [x, y]` inside it)                                                                                                                                                                                                                    |
| `pointer: loc`, `phase`, `x`, `y`                                            | one raw pointer event                                                                                                                                                                                                                                               |
| `wheel: loc`, `dx`, `dy`                                                     | a trackpad scroll at its centre                                                                                                                                                                                                                                     |
| `pinch: loc`, `by`                                                           | two fingers at its centre make it `by` times as large, and lift                                                                                                                                                                                                     |
| `resize: [w, h]`                                                             | the window is so large from now on                                                                                                                                                                                                                                  |
| `emit: route`, `event`, `data`                                               | the hub pushes an event to the route's followers                                                                                                                                                                                                                    |
| `fail: route`, `error?`                                                      | the route fails from now on: calls reject, followers get `error`                                                                                                                                                                                                    |
| `opened: path` / `surfaceHeight: {id, height}` / `reload: true`              | as the old steps below                                                                                                                                                                                                                                              |
| `action: label`                                                              | runs the House's registered action by its label, as Cmd-K or its shortcut does                                                                                                                                                                                      |
| `window: name`                                                               | the person is in the browser's window of that name from here on (tabs say theirs in `window`); a story begins in "1"                                                                                                                                                |
| `setting: label`, `button: label`                                            | presses that button on the row the House registered in Settings (`shell.registerSettings`), as the Settings page does                                                                                                                                               |
| `header: label`                                                              | fires a header item or a ••• menu item the House declared, by its label                                                                                                                                                                                             |
| `pickedFiles: [{name, type, data}]`                                          | answers the file dialog the House opened with those files (base64 `data`)                                                                                                                                                                                           |
| `pasteFiles: [{name, type, data}]`, `into?: loc`                             | pastes those files/images into the field (optionally tapped into first)                                                                                                                                                                                             |
| `dropFiles: [{name, type, data}]`, `at: loc`                                 | drops those files at the locator's centre                                                                                                                                                                                                                           |
| `dictation: {phase, levels?, text?, message?}`                               | the fake dictation seam: one host event played into the House (never the microphone)                                                                                                                                                                                |
| `app: "came"/"failed"/"stopped"` or a message, `nth?`, `pressed?`            | the page of an MCP server's app on the screen (the first, or the one in place `nth`) came, failed or was stopped; or it says that JSON-RPC message, `pressed: true` right after the person's press in it. No view runs here, so its page is always there once drawn |

A file in `pickedFiles`, `pasteFiles`, `dropFiles` or `carryFiles` is `{name, type, data}` with its base64
`data`, or `{name, type, size}`: the runner writes `size` zero bytes instead, so a story can pick a file too
large to spell out (an over-limit attachment) without megabytes of base64.

| Outcome                                    | Holds when                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| ------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `sees: loc` (`count?`)                     | it is drawn on screen, above no opacity (exactly `count` of them); `{text, within}` alone: the text under `within`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `doesntSee: loc`                           | it is not drawn: absent, or kept mounted at no opacity                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `focused: loc` (`ring?`)                   | it has keyboard focus; `ring: true`/`false` also proves whether its focus ring shows (the ring appears only for keyboard focus, never after a mouse press)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `sent: route`, `input?` / `notSent: route` | the House called or followed `route` (`input` matches as `expectCall`; `count`: exactly that many times)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `copied: text`                             | the House put exactly `text` on the clipboard (`shell.copy`, `{fx: "copy", text}`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `outside: url`                             | the page at exactly `url` was opened in the person's own browser, outside Intra (`kit.page_outside`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `dictation: "start"                        | "stop"                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | "cancel"` | the House asked the host for that dictation call |
| `appTold: JSON` / `appNotTold: JSON`       | an app was told something that holds this (`{"say": {…}}` for a message), or never was                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `glassShows: {key, min \| max}`            | colour variation inside `key`: at least `min` for glass, at most `max` for a solid popup                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `steady: key` (`fixed?`, `still?: true`)   | from before the phase's first action to the landed outcome, nothing shown under `key` moves (layout targets in place; one closing disclosure/fold, a growing last block and `fixed` window-relative judging allowed); `still`: a hover-only change, where nothing under `key` leaves the tree, changes keyed parent or moves left or top                                                                                                                                                                                                                                                                                                        |
| `smooth: key`                              | from before the phase's first action until its motion lands, judged on what is drawn with hub events committed as the app commits them: under `key` no element at rest jumps over 4 pt in one frame instead of travelling, no two texts are drawn over each other (a cross-fade in place — same line centre, so mixed-size texts centred in one row count as the same place — or two rows both travelling past each other, allowed), and no text shown whole dims below half and comes back; the phase steps at 60 fps. The keyed element may be a pinned overlay (the queue above the composer): it is judged on drawn frames wherever it sits |
| `lands: key`                               | the phase lets go of a dragged row: from that moment nothing drawn under `key` moves, nothing drawn before is gone, and from the first frame the hand is empty the row stands whole exactly where its open slot was. In a phase that starts after the landing, everything stays whole in its place while the hub answers                                                                                                                                                                                                                                                                                                                        |
| `turns: [key, n]`                          | over the phase (a slow drag one way) nothing drawn under `key` turns back up or down more than `n` times: a place opens once and closes once                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `between: [key, field, min, max]`          | `key`'s drawn `x`, `y`, `w`, `h` or corner radius `r` is strictly between `min` and `max`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `opacity: [key, min, max]`                 | `key`'s drawn opacity (its own times its layer's) is between `min` and `max` inclusive                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `soft: [key, sides]`                       | what is in `key` fades out now towards those sides, where it goes on: `"left right"`, `""` for none                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `fillsDiffer: [keyA, keyB]`                | the two are painted with different fills as they stand now: a hovered tile against a resting one                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `sameCentre: [keyA, keyB, tol?]`           | both keys' drawn centre lines (`y + h/2`) agree within `tol` pt (default 1.5): an icon and its label centred on one axis                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `sameLeft: [keyA, keyB, inkB?, tol?]`      | `keyB`'s left edge plus `inkB` (its glyph's inset) equals `keyA`'s within `tol` pt (default 0.5): a container's tray, text and icon on one left axis                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `apart: [keyA, keyB]`                      | both keys' drawn rects do not intersect: a toast clear of a send glyph                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `inside: [inner, outer, pad?]`             | `inner`'s drawn rect, with `pad` pt of room on every side, sits inside `outer`'s: a field's focus ring clear of the panel that clips it                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `cost: {...}`                              | the phase's counted work stays within each named budget: `layout` (Taffy solver evaluations), `measure` (text-bearing nodes the text-layout sweep visited), `placed` (nodes placed), `commits` (runtime commits), `renders` (House main-view runs); each is a number or `"<=N"`                                                                                                                                                                                                                                                                                                                                                                 |

The virtual clock only advances to an outcome: one frame after an action (an action step frames once,
at its end: no fixed waits inside `type`/`paste`/`ime`, whose taps, commits and pastes queue in order
into that frame); for a `then`, until every outcome holds, jumping to the next timer (up to
`OUTCOME_HORIZON` = 60 s: a screen's slow timer must be reachable in a story, while a
missing outcome still fails the story in bounded steps, capped at 240 frames; while only an ambient
`busy` loop is shown, its ticks are paint, not activity: the clock steps at least 0.25 s and those
frames spend no budget, the horizon bounds them), or until nothing moves or is
scheduled. A landing first takes a 0.5 s step when motion or a due timer remains, then goes on while
the next 16 ms frame still changes a box, an opacity or a press or enter scale (at most 4 long
steps; ambient `El::busy` loops such as a running label's shimmer change none). A tree that came to
rest is judged by the layout rules whatever still loops, so light and dark are judged alike: dark's
selected-row drift never hides a flaw, and a timer firing as a step ends never leaves a frame
mid-entrance to be judged.
While a `steady` or `smooth` watch is on, every longer step is cut into 16 ms frames, so a timer's
whole motion never passes between two judged frames.
`cost` is counted work, never wall clock, so the same story does the same work on any machine: it
sums the phase's frames (commits and renders exactly; the layout counters once per committing frame,
from the runtime's most recent layout pass) and is judged on the frame the other outcomes hold on,
and once more at the end of the phase so the first landing step counts too; the frames after it,
which only watch the tree come to rest, are the runner's own and are not counted. It never advances the clock
by itself.
A fixture's `$FIXTURE/<file>` references expand to a synthetic `/fixture-<hash>/` root
beside the story file, never the checkout's real path, so no outcome depends on where the checkout
lives (disk readers resolve the synthetic root back to the real file); expansion refuses a fixture
whose data still carries the real directory after rewriting.
A House in a story (and in a test) loads with the strict 250 ms JS slice
(`house::TEST_TURN_SLICE`): a turn that computes longer than it stops the story, so a slow frame
fails there. The installed app loads with a hang slice instead (`house::APP_TURN_SLICE`, 3000 ms):
a cold launch or a heavy real-data draw must draw, never raise the error card (#527), and a turn
past 250 ms logs one rate-limited warning. Both slices name their own number in the stop's
message, and the infinite-loop kill switch trips at either.
Every step is also timed, with no opt-in: each frame's thread-CPU time (the House's render, the
commit and the layout; paint is timed by an old test's `frameUnder`) is measured, core-calibrated (`runner::frame_scale`: a fixed spin recalibrates this
thread every 50 ms of thread CPU, so raw ms convert to P-core-equivalent ms and a loaded
machine's slower core or throttled frequency cannot inflate them — the print shows raw beside
calibrated), and the slowest frame of a step must stay within the frame budget — 8 ms by
default at the story's size (a failure is a frame a quarter over the budget, headroom for one
frame's jitter). A House sets its
budget in `plugin.json` (`"budgetMs"`), a story file in its `given`, a story on the story itself;
a stricter budget needs nothing, a looser one needs `"budgetHatch": "<why> · #<issue>"` at the
level that loosens it (the issue is filed first; the hatch is the tracked debt, never a silent
baseline), and a budget over the default with no hatch fails the story before it runs. An
over-budget step re-plays the whole story up to 3 more times and is judged on the minimum
slowest frame across attempts (a load spike inflates one attempt; a real regression is over in
every one), then fails naming the step and that minimum time. A worst-case story (a long list scrolled, a big tree folded, a board
panned, a long composer typed in) is what makes the budget see real sizes.
Invariants run on the given, after every action and on every outcome; `steady` and `smooth` judge each frame of
their phase — among them `float-fit`: an open float's box and every part drawn inside it stay 8pt inside
the window (the runner hands the invariants the window size; `<float>` flips and caps its box to
the room left and the overlay's list scrolls inside the cap).

A chat with a `cwd` and no `projectPath` is of the project in that folder, unless the folder is named after the chat;
`"projectPath": null` says it has none.
