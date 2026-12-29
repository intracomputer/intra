# Stories

Runs `plugins/*/house/stories/*.json` unchanged against the Blood screens, headless. The files' format is in
`FORMAT.md`.

`scripts/blood.sh stories ui [<words>...]` plays them, dark and light, and holds each last frame beside the kept one: all, or only the
screens (`browser`, `code`, `viewer`, `kit`), files and stories named so. It ends with one count a screen: what passes, how many of
those look different, what does something else, and what the runner can't play yet and why. All of it takes about 10 s once built. The program is `ui/judge`.

- `story`, `given`, `real_size`, `repeat`: a file into what is given, done and checked.
- `tree`: one drawn frame, the only thing the rest reads. `find` finds what a person sees, `like` compares words and JSON.
  Words a piece paints itself (a text field, a page of markdown) are its element's text, its lines joined by a space.
  A text field is found once its screen names it: `v.name(key, .TextField, "Message", 0)` right after `input.draw`.
- `checks`: a `then` judged on one frame. `steady`, `smooth`, `drag`: judged on every frame of a phase.
- `play`, `act`, `scene`: the story on a screen: what is done, the time that passes, and the frame read back. After every phase
  the whole screen is drawn again from nothing and must be the same.
  A screen copies with `out.outside(kit.route("clipboard.write", …))` and `{"text": …}`, and pastes with `clipboard.read`, whose answer is the same.
- `Around` (in `act`): what the frame around a screen hands it, for `header`, `action` and a shortcut's `key`. A screen with no frame has none.
- `hub`, `store`, `page`: the made-up hub, its `data.*` store and its pages. A route a story leaves out answers the example in its
  contract (`filled` in `given`).
- `kept`: a last frame as it is kept. `compare` tells apart two things: what a frame says (`does`: each role, name, state, what a field
  holds, the words), wherever it stands, and how it looks (`looks`: place, size, corners, colours, icon), by its keys.
  The one tolerance is at the top of `compare`: 1 pt, and 3 of 255 in a colour.
- `rules`: what holds on every screen: words stand out and are not cut, buttons have names, what takes a press shows another pointer than the arrow, nothing overlaps or spills out.
  And no handler answers an event its `ui.Hears` says no to: a story asks it all the same.

- `parts`: what a person can act on, read from what each screen declares: nobody keeps the list. `pressed` presses this Mac's own keys
  (`keyboard`, `mac/keys.m`: AppKit's events, through the input method) in each kind of part once: letters,
  Space, an accent, a key held down, the arrows and the editing chords, after each way of getting the keyboard. What a part must hear is what
  it says in `ui.Hears.keys`. On Linux (`linux/keys.c`) the same events begin in the queue of a headless window; what needs the Mac's
  input method or its pasteboard is named at the end of the run, as not pressed. A part that fails fails that story; a board's is named `kit/keys-<piece>`.
  They go in when the story has ended, in the screen drawn again as it stood when that kind first showed; where that is not the same to the
  last piece, the story is played again. Which story presses which kind is dealt before a run from what the last green one showed
  (`scripts/lib/stories-keys.py`); a kind that its story no longer shows is pressed at the end of the run, in one that does.

Every check and rule is tested on a right screen and a wrong one. A check the runner does not know fails.

## What passes, and the kept frames

`ui/judge/PASSED` has a line for each story and mode that passed: its name, and the name of its last frame. The frames are ours, in
`/Volumes/IntraWork/runs/keep/frames`, found by what is in them, so branches never write over each other's. A new story that
passes gets its line from the run: commit it with the screen.

- A story that fails, new or old, or no longer says what its frame said, fails the run.
- One that only looks different is named, and fails it too. When it should look so, run it again with `--keep` and commit the new line.
  A look nobody asked for is a bug. `--keep` never passes a story whose own checks fail.
- Take a line out only with the story it names.

`ui/judge/MAC_ONLY` names each story that a Linux machine can't pass, with its reason. A run there says them as "Mac only", never as
passed, and fails when a story that is not on the list fails, or when one on it passes. A Mac does not read the list.

`ui/judge/frame.blood` puts one plug-in in the app's own window (`shell.Window`), so a story can't pass on a part the app's window
lacks; the viewer stands alone. The right panel is open from the start and as wide as the story says (`"rightPanel": 340`, a new one's width);
where it says nothing, or 0, it is shut and the story opens it. The kept frame is only what the end is held to. The kit's boards (`gallery`) are held cell by cell: give each state the key `<piece>-<state>-cell`.

`scripts/blood.sh stories ui <words> --picture <folder>` draws each named story there as one PNG a mode: the kept frame on the left,
the one now on the right, what differs outlined in both and said under them. The kept one is drawn again from what was kept of it, so
its text sizes are worked out from their boxes. A story that stopped is drawn where it stopped.

What the stories use (1,158 in Code, Browser and Viewer), and what each needs from a screen:

| Verb                                                               | Uses                      | Needs                                                   |
| ------------------------------------------------------------------ | ------------------------- | ------------------------------------------------------- |
| press                                                              | 2190                      | names; a pointer down and up at a drawn point           |
| key, type, focus, paste, ime                                       | 811, 475, 11, 2, 1        | the focused field, and `Input.Key`, `Commit`, `Preedit` |
| emit, answer, fail                                                 | 483, 59, 21               | the made-up hub                                         |
| pointer, wheel, drag                                               | 331, 54, 36               | drawn rects, one frame between moves                    |
| header, action, setting, reload, opened, surfaceHeight             | 50, 24, 12, 5, 3, 16      | what the frame around a screen tells it                 |
| pickedFiles, pasteFiles, dropFiles, carryFiles, dictation          | 15, 12, 2, 2, 5           | the outside world as effects a story answers            |
| sees, doesntSee, focused                                           | 2635, 687, 8              | names, clips, opacity, focus                            |
| sent, notSent                                                      | 791, 138                  | the made-up hub's record                                |
| between, apart, inside, opacity, sameLeft, sameCentre, fillsDiffer | 205, 45, 11, 13, 15, 2, 3 | drawn rects and fills by key                            |
| steady, smooth, lands, turns                                       | 191, 68, 28, 2            | every frame of a phase                                  |
| cost                                                               | 22                        | what was built, by part                                 |
| copied, clipboard, dictation                                       | 5, 3, 5                   | effects                                                 |

`cost` counts the screen's draws (`commits`, `renders`) and the pieces that stood in them (`placed`). `layout` and `measure`
have no like here, since one pass lays all of a tree: only a budget of 0, which means no redraw, is judged.
