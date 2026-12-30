# The UI in Blood

`blood-ui` is our copy of Blood's `pkg/ui` (its changes: `PATCHES.md`). `kit` is the one kit: theme, pieces, and how a
screen is written. `example` is one small screen, to copy from. `stories` runs the story files. `lexers` colours code,
80 languages, from `lexers/highlights.wasm`: its `gen_*.blood` are written on every run and never committed. `text` lays out words, with
one line layout for a label, a field and a page of markdown (`Doc`, read as it arrives), and code as rows: a file or a
diff (`Sheet`), compared by `changes`. It does not know the kit, which draws with it. Each screen is its own package beside them: a folder with a `package.blood`.

`scripts/blood.sh check ui [<package>]`, `test ui <package> [-k "<words>"]`. Colours and sizes come from
`hub/theme-defaults.json`, written to `kit/defaults.blood` on every run.

The loop, while you change a screen:

- `./dev ui <name>` opens a screen or a piece and draws it again at every save, about 5 s after it on a busy Mac, with its open menu, scroll
  and typed words kept. `--picture <file.png>` is for an agent: no window, both themes written after every save. A name is
  - a story's file or a word of it, of one plug-in or of any: `code/97-chat-done`, `code/sidebar`, `browser`. It is played to its end over
    its own made-up hub. `--<words>` after it picks a story of the file by its title.
  - `settings` or a page of it, `settings/Providers`, over the answers the contract gives as examples.
  - a sheet of the kit: `button`, `menu`, the names in `gallery`.

  What does it is `reload`; it is no part of the app's library.

- `scripts/blood.sh stories ui 01-tabs-render` plays the files or stories named so and says what differs. About 5 s after an edit, 2 s
  with nothing changed. `kit`, `code`, `browser` or `viewer` alone plays that screen; no word plays all (10 s once built).
- `--picture <folder>` draws each as it was kept beside how it looks now. One that should look different is kept anew with `--keep`.
- Before you land: `check ui`, `test ui <package>` for each package you changed, and the stories that show what you changed, by their
  words. No word plays all: for a change to the kit that every screen shows, never as a matter of course.

A package that uses `ui`, `text` or `input` says `allow_ffi: true` on that line of its `package.blood`. Without it, `check ui`
refuses _their_ window tests ("does not declare capability `.Ffi`"), while a check of either package alone passes.

`hub` is every route and record of the contract, written from `contract/routes` and Code's `routes.json` on every run: `threads.follow` is
`hub.threads_follow(.{ thread_id, limit: .Some(100) })`, its records are `hub.RowsSnapshot`, `hub.Row`, with their choices as enums
(`.Running`). `hub.take(mut s.rows, answer)` folds any answer of a stream into a `kit.Data` and says what it changed.

`webchat` is the same screens as a page's wasm, on `blood-ui/web`, reaching a hub by `hub/road.blood` and `hub/road.js`;
`web/` makes it the page a phone opens. `scripts/web-screen.sh <folder>` builds it, and `node ui/webchat/prove.mjs
<folder> <pictures>` opens it in headless Chromium over a story's made-up hub and holds it to a press, typed words and the
wheel. `prove-phone.mjs`, with the same two folders, does it as a phone, with a finger.

**A phone** is a window narrower than `kit.PHONE_W` (`kit/phone.blood`): the same screens and pieces, and the theme says so. What is pressed is
then at least 44 high (`Theme.tap`), nothing waits for a pointer, and the window is one screen at a time (`shell/phone.blood`). A piece that
stands otherwise there asks `cx.phone()`, never a width of its own. Stories: `phone`.

`host` is the library Chromium loads. `host/try/run.sh` uses it in a plain window of our own (with `turns` after the folder, only the switch between dark and light, picture by picture), `host/try/chromium.sh` in the real
Chromium with a real hub: the window moves, its buttons act and its edges resize. Both off every display:
`ui/host/try/chromium.sh <folder>`, about a minute, in four parts side by side; with `TRY_PICTURES=1` it keeps its pictures.

## A screen

State is a struct, what can happen is an enum, and three functions join them. `example/home.blood` is a whole one.

```blood
@derive(kit.Takes) enum Msg { Pick(u64), Files(kit.Answer), Note(kit.Ev<NoteMsg>) }
struct Home { picked: u64 = 0, files: kit.Data<Vec<str>> = kit.Data.new<Vec<str>>(), note: kit.Slot<Note, NoteMsg> }

impl kit.Screen<Msg> for Home {
    fn draw(s: Home, cx: kit.Cx, mut v: ui.View<kit.Ev<Msg>>) { … }          // state to pieces; changes nothing
    fn on(mut s: Home, msg: Msg, mut out: kit.Out<Msg>) { match msg { … } }  // the only place state changes
    fn reads(s: Home, mut r: kit.Reads<Msg>) { r.follow(files_list("/"), Msg.Files) }
    fn children(mut s: Home, mut c: kit.Children<Msg>) { c.at(mut s.note, Msg.Note) }
}
fn files_list(path: str) -> kit.Route { kit.route("files.list", path) }      // a route is named once
```

- **Reads** are named from the state after every message. A new one is asked, one no longer named is stopped. `follow` is a
  stream, `query` one answer, `every` the clock. After `r.since(count)`, queries are asked again when `count` changes. The answer is a message; `Data.take` keeps it, or why there is none.
- **Out** is everything else: `ask` a route once, `outside` (clipboard, file picker, links), `refresh` a query wherever the window
  reads it (`refresh_at` for one folder's or chat's), `send` and
  `after` a message to itself, `focus`. A screen touches nothing outside in any other way, so it can run in the app or
  in a plug-in's own program and never knows which.
- **Every message enum has `@derive(kit.Takes)`.** A question is kept as its finished message with an empty answer inside, so
  give it the message's own name (`Msg.Files`) and read the answer in `on`. A function that reads it first stops at the ask.
  An enum inside a message that carries what is typed (`kit.CommandDo`) has it too: a letter is then put into the message, and
  the window is drawn once for it. Without it the window is drawn twice more, to ask the field and after its answer.
- **A screen in a screen** is a `Slot` in the state. Draw it with `kit.show(mut v, cx, "note", s.note, Msg.Note)`, pass its
  events on with `.Note(ev) => s.note.on(ev, mut out, Msg.Note)`, and list it in `children`,
  with `shown` false while nobody sees it: it reads nothing then, and all of it again when it is back.
- **A pane** is a screen in a screen that also reads and changes something its parent holds: `impl kit.Pane<Shared, Msg>`, whose functions
  get that value after the state. `Slot.of`, `kit.show_with`, `s.composer.on_with(ev, mut s.shared, mut out, Msg.Composer)` and
  `c.with(mut s.composer, mut s.shared, Msg.Composer)`. Its reads follow the shared value, and `catch_up` is where it works out what it keeps
  from it. `example/pane_tests.blood` is two of them over one file.
- **One of several** (a folder, a chat): `r.follow_for(key, route, Msg.Files)` and `out.ask_for` give the message the key beside the answer.
  `out.tell(route)` is for a write nobody waits for.

## Parts: nothing redraws for nothing

A row, a message, a card is a part: a struct of **what it shows**, and how that is drawn.

```blood
@derive(Hash) struct FileRow { name: str, ix: u64, picked: bool }
impl kit.Part<Msg> for FileRow {
    fn draw(r: FileRow, cx: kit.Cx, key: str, mut v: ui.View<kit.Ev<Msg>>) {
        kit.row(mut v, cx, key, .{ gap: .S4 }) { mut v =>
            kit.button(mut v, cx, "pick", r.name, .{ variant: .Ghost, selected: r.picked }, .Pick(r.ix))
        }
    }
}
kit.part(mut v, cx, "file-${f.path}", FileRow { name: f.name.clone(), ix, picked: s.picked == ix })
```

It is drawn again only when a field, the theme, the window's size or its own kept state changes. So give it answers
(`picked`), never what they come from (`s.picked`), and never the whole list. Its outer piece takes `key`. No code counts redraws.

**Kept state** is what a piece owns and no one else needs: a fold, an open menu. `let id = v.scope_id().child(key).child("fold")`,
read it with `cx.flag(id)`, change it with the event `cx.keep(id, .Flag(!open))`. It redraws only the part it is in.

## Pieces

`kit.row`, `col`, `stack`, `scroll`, `space`, `text`, `button`. Options are a struct, `.{ gap: .S4, depth: .Rise }`, and every value is
a token: no raw sizes, no raw colours. A depth brings its colour, corners and edge. Never measure text, ask what is hovered
or read the window in a `draw`: use `cx.frame`, and let the piece do its own hover, scroll, typing and motion.

**Names.** `key` says which piece it is among its siblings and stays the same while the piece is the same: `"file-${id}"`, never
the row's number in a list that moves. A story finds a piece by role and label, as a screen reader does: words on it are its
label, and one without words needs one.

## Blood, in practice

- `match x { .Got(a) => … }` reads; clone what you keep. A message constructor is a function: `Msg.Files`.
- `from {}` on a trait's function stops its implementations from passing one. Leave it off.
- A test runs the screen as the host does, `example/home_tests.blood`: events in, asks out through `take_asks`.
