# The story file

A story says what is there (`given`) and what the person does (`when`); `./dev ui <file or word of a title>` draws the screen as it
then stands (README.md). It finds things as a person does, by role and label. Files: `plugins/*/house/stories/*.json`.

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
      "and": [{ "when": [{ "key": "Escape" }] }]
    }
  ]
}
```

`given` (file-wide, merged under each story's own; `hub` merges per route): `use` (named givens, below),
`size`, `hub` (as below: answers, `{"events": [...]}` streams, `{"error": ...}`, `$FIXTURE/<file>`
expanding anywhere in the fixture, markdown text included), `seam`
(a contract state, below), `window` (true: the whole window, with the sidebar's search and both plug-ins), `panel` (sidebar width), `rightPanel` (the right panel is open from the start, this wide; not said, or 0: it is shut),
A `given` may also be a list of named givens (and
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

Many like items are written once, never spelled out: in any array of a story file,
`{"$repeat": 300, "of": x}` stands for 300 copies of `x`, spliced where it stood (`of` may be a
list, spliced whole each turn). `i` counts from 0 (`"from": 1` starts later; `"as": "j"` names an
inner loop, which still sees the outer ones). In `of`'s strings, `{i}` is the count; `{i*10+1}`,
`{i/6%24}` apply `* / % + -` left to right, with whole numbers or outer names (`{i*50+j}`); `{i:3}`
pads with zeros; `{2026-01-31+i}` is that many days later; a string that is only `"#{i+1}"` is a
number. Text in braces that names no loop stays as written. A story file over 3,500 lines
fails `scripts/ui-guards.mjs`. An item that breaks the pattern (the one active tab) is written out
beside the repeat. The three browser tabs givens stub the Browser
House's own tab stream, `browser-native.tabs` (the person's half of the browser's routes), never
`browser.tabs`. `when` is a list of actions, and `and` more such
phases in order. One key per entry, plus its arguments.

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
