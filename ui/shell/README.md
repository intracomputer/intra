# The frame

The window around every screen: one sidebar, the header, the page or two beside each other, the right panel, Cmd-K,
toasts and the keys. The look and the rules are today's `rune/shell` and `plugins/frame`.

## A plug-in's screen in the window

Browser's page is a `v.surface_styled("browser-surface", kit.SLOT_PAGE, …)` with the `.Panel` radius: the web page is under the window, so its card has no fill,
and a tab with no web page paints its own.

Its page is `kit.Screen.draw`. Everything else is `shell.House`, and each part may be left out:

```blood
impl shell.House<Msg> for Browser {
    fn tabs(s: Browser) -> Vec<shell.Tab> { … }                            // its tabs, each with its kind and where it stands
    fn piece(s: Browser, cx: kit.Cx, mut v: ui.View<kit.Ev<Msg>>, p: shell.Piece) { … }   // draws a row, a tile or a section the sidebar asks for
    fn centre(s: Browser, cx: kit.Cx, mut v: ui.View<kit.Ev<Msg>>) { … }   // the middle of the header
    fn panel(s: Browser, cx: kit.Cx, mut v: ui.View<kit.Ev<Msg>>) { … }    // under the right panel's tabs
    fn bar(s: Browser) -> shell.Bar<Msg> { … }                             // header buttons, the More menu
    fn rail(s: Browser) -> shell.Rail { … }                                // the right panel's tabs
    fn actions(s: Browser) -> Vec<shell.Action<Msg>> { … }                 // Cmd-K, keys, the sidebar's "+"
    fn hears(s: Browser, h: shell.Heard) -> Option<Msg> { … }                          // what the frame says: front, a tab picked
    fn finds(s: Browser, words: str) -> Vec<shell.Found<Msg>> { … }                    // what it has for Cmd-K's words: tabs, bookmarks
    fn wants(s: Browser, m: Msg) -> Option<shell.Want> { … }                           // what one of its messages asks of the frame
    fn kinds(s: Browser) -> Vec<shell.Kind> { … }                                      // the kinds of tab it makes in the box of New tab
    fn inside(s: Browser, cx: kit.Cx, mut v: ui.View<kit.Ev<Msg>>, kind: str) { … }    // what the box holds, turned to that kind
    fn words(s: Browser, kind: str) -> str { … }                                       // what is typed there, for the kind it turns to
}
```

- An action carries its **message**, so there is no id to match: `Action { id: "new-tab", label: "New tab", keys: shell.chord("cmd-t"),
  add: .Some(2), msg: .NewTab }`. `id` only names the button for a story.
- To ask the frame for something, have a message for it, `Msg.Frame(shell.Want)`, and answer it in `wants`. Any press can send it, and
  so can `out.send(.Frame(.Settings("code-providers")))`.
- These functions change nothing and are read often: give them answers the state already holds.
- Rows of the sidebar are the kit's; the frame gives the scroll, the edges and the gap between sections.
- A page and a chat are two kinds of one tab (`tab.blood`), and the frame keeps their one order (`order.blood`).
- What may be let go where is one table, `lands` in `spots.blood`. Every list asks it what to take, a new thing or place compiles only
  with its answers, and `ui/app/drops_tests.blood` plays every pair of it.

Settings implements `shell.Settings`: its pages, for the sidebar's list and Cmd-K. Its page is its `kit.Screen.draw`.

## Panes

The window can show more than one thing: the page in front and panes beside it, each a card with its own bar over it (the
title or the address, and ×). With none beside it the window is as it was. `split.blood` is the model; `panes.blood`
draws it. A pane is `{of, id}`: a plug-in and the id it knows the thing by. The shell reads nothing into the id.

- **Opening:** a row of the sidebar let go on the right half of the page. The sidebar draws the rows as before.
- **Whose it is:** a split is remembered by the row it was made from (`Splits`, by `Tab.row_key`). That row in front
  brings both back; any other shows alone. × ends the split and closes or settles nothing. A tab or thread closed in the
  sidebar leaves every split that held it. The hub keeps them with the window, so they are back after a restart.
- **What a plug-in gives:** its header for the bar (`House.bar`, `House.centre`) or its own head for the pane (`House.pane_head`), and what
  stands in the card (`House.paned`, after `Heard.Pane(id)`). The browser's pane is its own page.
- **Web pages:** the host is told the whole list each time, the tab and the slot of each (`Panes.tabs`), and reads the
  places from the scene. Several panes may be the browser's. A plug-in that can draw one pane says so to `Panes.open`.
- **Which is used:** the one pressed or written in last, with a ring.
- **×:** on a pane's bar it takes that pane away; on the bar of the page in front, the pane's thing shows alone.
- **Widths:** the divider left of a pane, as the right panel's. In a narrow window a pane that does not fit waits. A phone
  has no panes.

## The box of New tab

One box makes every kind of tab. A plug-in names its `kinds` and draws each one's inside; the window has the row of kinds, Tab and
Shift-Tab, and the box itself. `Heard.Make { kind, words, place }` says that the box now shows that kind, with the words that came
along; `Heard.Unmade` that it is shut. To open it for a place: `Want.New { kind: "ask", place: "/work/app" }`; `place` is "" for none.
What comes of Return is the plug-in's.

## Keys

`Window.key(key, mods)` is the one place a chord is decided: it answers the message it runs, or none, and changes nothing. The host asks
it before the page, Chromium's menu or a field may have the key, and runs the message. None: the key goes on to the focused field,
or to the page. Escape is not there: whatever is open and on top declares its own.
Cmd-W is always the window's (`ui/app/app.blood`): with no message for it, it closes nothing, and neither the page nor Chromium hears it.

Cmd-Z is the Undo on the screen: that of the last note that offers one, whoever said it (`Toast.undo` is all it takes), until the note goes, a page is
used, or something is done since. A field that has the cursor keeps it where `House.writes` says so.

An Undo of a plug-in's (an action with `yields`) is not a focused field's: the host asks `Window.yields` and lets the field have the key. Nor
is it a page's: `Heard.PageUsed` tells a plug-in that the person pressed or typed in one, and it takes the key back from its action.

The order: the plug-in in front, then what the other one has with `reach: .Window`, then the frame's own (`FRAME_KEYS`). An action's
`reach` says how far its keys go. `Page`: while its plug-in's page is what is seen. `Over`: from Settings and Cmd-K over that page too, which
close first (`Msg.Through`). `Window`: whoever is in front. A browser's keys are the window's: Code and Settings in front have only those they
name themselves. Such an action answers `.Show` for its message in `wants`, which brings its plug-in to the front. An open menu or dialog
closes before any key runs (`app.chord`).

A key is written once, in `FRAME_KEYS` or in `browser.KEYS`, and every hint of it is read there: Cmd-K, the header, the More menu, and the
Mac's menu bar, which is Chromium's (`ui/app/menu_bar.blood`). A new item of Chromium's there loses its key until `menu_bar.blood` knows it.
