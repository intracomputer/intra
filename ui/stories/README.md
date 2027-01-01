# Stories

A story is a screen with made-up data and what a person did to it. `./dev ui <file or word of a title>` opens one of
`plugins/*/house/stories/*.json` on the Blood screens and draws it, in a window or to a picture. The files' format is in `FORMAT.md`.

Stories judge nothing. A test that follows the implementation is not written here or anywhere (`scripts/tests-that-stay.txt` names
what may be added to).

- `story`, `given`, `real_size`, `repeat`, `projects`: a file into what is given and done.
- `live`, `play`, `act`, `scene`: the story on a screen: what is done, the time that passes, and the frame read back.
- `tree`, `find`, `like`: one drawn frame, what a person can see and press in it, and how words and JSON are compared.
- `hub`, `store`, `page`: the made-up hub, its `data.*` store and its pages. A route a story leaves out answers the example in its
  contract (`filled` in `given`).
- `Around` (in `act`): what the frame around a screen hands it, for `header`, `action` and a shortcut's `key`.

`ui/judge/frame.blood` puts one plug-in in the app's own window (`shell.Window`); the viewer stands alone.
