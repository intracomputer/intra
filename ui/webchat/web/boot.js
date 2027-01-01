// The screen as a page holds it: the kit's fonts and how wide each letter is in them before the first frame, then what the
// screen asks carried to whoever answers it (`open`). All else is `ui.web`'s own host.
import { start } from "./host.js";
import { pictures } from "./pictures.js";
import { webs } from "./webs.js";
import { FACES, widthOf } from "./text.js";

// The kit's font slots (ui/kit/theme.blood, `fonts`): slot, file, weight.
const KIT = [
  [16, "HostGrotesk", 400],
  [17, "HostGrotesk", 500],
  [18, "HostGrotesk", 600],
  [19, "CommitMono-400", 400],
  [20, "CommitMono-500", 500],
  [21, "Icons", 400],
  [22, "Keys", 400],
  [23, "Heads", 400],
  [24, "Heads", 500],
  [25, "Heads", 600],
  [26, "Phosphor", 400],
];
// Where they lack a letter, one that goes with them.
const REST = { Commit: 'ui-monospace,"Roboto Mono",monospace', Host: "sans-serif" };
// ui/webchat/measure.blood reads a table in this order: two reaches, then a width for each letter below `LOW_END`. The fonts of icons
// have none of those letters, and to measure one a face lacks the browser looks through all fonts of the phone.
const LOW_END = 0x80;
const WORDS = /^(HostGrotesk|CommitMono|Keys|Heads)/;

async function fonts() {
  await Promise.all(
    [...new Set(KIT.map(([, file]) => file))].map(async (file) => {
      const face = new FontFace(`kit-${file}`, `url(fonts/${file}.ttf)`, { weight: "100 900" });
      document.fonts.add(await face.load());
    }),
  );
  for (const [slot, file, weight] of KIT)
    FACES[slot] =
      `${weight} {s}px "kit-${file}",${file.startsWith("Commit") ? REST.Commit : REST.Host}`;
}

function advances(face, all) {
  const ctx = document.createElement("canvas").getContext("2d");
  ctx.font = FACES[face].replace("{s}", "100");
  ctx.fontKerning = "none";
  const table = new Float32Array(2 + LOW_END);
  // How far a font reaches is its own, whatever is measured; an icon font has no letter to measure.
  const line = ctx.measureText("");
  table[0] = line.fontBoundingBoxAscent / 100;
  table[1] = line.fontBoundingBoxDescent / 100;
  // The last one, 127, is no letter: no font has it, so all of them would be looked through.
  for (let c = 32; all && c < LOW_END - 1; c++)
    table[2 + c] = ctx.measureText(String.fromCodePoint(c)).width / 100;
  return table;
}

/** What the wasm asks while it lays out: a letter or a word the tables don't have, as wide as the painter sets it. */
const lends = (memory) => ({
  page_width: (face, at, length) =>
    widthOf(face, decode.decode(new Uint8Array(memory(), at, Number(length)))),
});

// `window.js` calls this once, with the open surface and a way to lend bytes to the wasm. `connect(deliver)` answers the road
// the screen's asks take: `ask(one)`, which calls `deliver(id, kind, text)` (ui/hub/road.blood).
const booted =
  (connect, ready) =>
  async ({ exports: wasm, handle, lend }) => {
    await ready;
    // The faces of the host's own examples are not drawn here.
    for (const [face, file] of KIT) {
      const table = advances(face, WORDS.test(file));
      lend(table, (ptr, length) => wasm.webchat_widths(handle, face, ptr, length / 4));
    }
    wasm.webchat_dark(handle, dark.matches);
    Object.assign(app, own(wasm, handle, lend));
    app.answer = (id, kind, text) =>
      queueMicrotask(() => {
        lend(encode.encode(text), (ptr, length) =>
          wasm.webchat_answer(handle, BigInt(id), kind, ptr, length),
        );
        app.step?.();
      });
    app.road = connect(app.answer);
    wasm.webchat_open(handle);
  };

// What the page and its application tell each other beside frames and presses (ui/webchat/main.blood, "The page's own").
const app = {};
const dark = matchMedia("(prefers-color-scheme: dark)");
const encode = new TextEncoder(),
  decode = new TextDecoder();

function own(wasm, handle, lend) {
  const AT = 40;
  const words = wasm.blood_alloc(AT, 16) >>> 0;
  // Bytes the wasm has for the page: it says how many, then fills as many.
  const take = (read) => {
    const size = read(words, 0);
    if (!size) return "";
    const at = wasm.blood_alloc(size, 16) >>> 0;
    try {
      read(at, size);
      return decode.decode(new Uint8Array(wasm.memory.buffer, at, size));
    } finally {
      wasm.blood_free(at, size);
    }
  };
  let top = 0,
    foot = 0,
    pushed = 0,
    leaving = false;
  const shots = pictures({
    media: (...asked) => app.road.media(...asked),
    chat: () => take((ptr, cap) => wasm.webchat_chat(handle, ptr, cap)),
  });
  async function hang(one) {
    let came = null;
    try {
      came = await shots.paint(one, app.scale());
    } catch {}
    if (came && !wanted.has(one.image)) return came.image.close();
    if (came) app.picture(one.image, came.image);
    wasm.webchat_picture(handle, one.image, came?.w ?? 0, came?.h ?? 0);
    app.step();
  }
  const wanted = new Set();
  function picture() {
    const words = take((ptr, cap) => wasm.webchat_pictures(handle, ptr, cap));
    if (!words) return;
    const { open, gone } = JSON.parse(words);
    for (const image of gone) {
      wanted.delete(image);
      app.picture(image, null);
    }
    for (const one of open) {
      wanted.add(one.image);
      void hang(one);
    }
  }
  /** Pictures and films open large here; another file is the computer's to show. */
  function looks({ id, route, input }) {
    if (route !== "viewer.open") return false;
    const { items, index } = JSON.parse(input);
    if (!shots.shows(items)) return false;
    shots.open(items, index, () => history.back());
    app.answer(id, 0, input);
    return true;
  }
  const pages = webs(wasm, handle, lend, take, () => app.step());
  // The browser's Back takes the top screen away: each has an entry of its own in the history.
  const follow = () => {
    if (leaving) return;
    const depth = wasm.webchat_depth(handle) + (shots.isOpen ? 1 : 0);
    if (pushed > depth) {
      leaving = true;
      history.go(depth - pushed);
      return;
    }
    while (pushed < depth) history.pushState({ screens: ++pushed }, "");
  };
  addEventListener("popstate", (e) => {
    const to = e.state?.screens ?? 0;
    if (leaving) {
      leaving = false;
      pushed = to;
      follow();
      return;
    }
    for (; pushed > to; pushed--) {
      if (shots.isOpen) shots.close();
      else wasm.webchat_back(handle);
    }
    if (pushed < to) pushed = to;
    app.step();
  });
  return {
    // What the screen asked since the last time goes its road.
    pump() {
      if (!app.road) return;
      const asks = take((ptr, cap) => wasm.webchat_asks(handle, ptr, cap));
      if (asks) for (const one of JSON.parse(asks)) looks(one) || app.road.ask(one);
    },
    words: (x, y) => wasm.webchat_under(handle, x, y) === 1,
    grip: (x, y) => wasm.webchat_under(handle, x, y) === 2,
    drag: (x, y, dx, dy, pulls) => !!wasm.webchat_drag(handle, x, y, dx, dy, pulls ? 1 : 0),
    write: (op, anchor, caret, text) =>
      lend(encode.encode(text), (ptr, length) =>
        wasm.webchat_write(handle, op, anchor, caret, ptr, length),
      ),
    written() {
      if (!wasm.webchat_written(handle, words, AT / 4)) return null;
      const v = new Uint32Array(wasm.memory.buffer, words, AT / 4);
      const [rect, anchor, caret, hidden] = [
        [...v.subarray(2, 6)].map((n) => n / 16),
        v[6],
        v[7],
        v[9] === 1,
      ];
      const raw = v[9] === 2;
      return {
        rect,
        anchor,
        caret,
        hidden,
        raw,
        text: v[8] ? take((ptr, cap) => wasm.webchat_written_text(handle, ptr, cap)) : "",
      };
    },
    after() {
      if (app.onSettings && wasm.webchat_settings(handle)) {
        app.onSettings();
        queueMicrotask(() => app.step?.());
      }
      app.pump();
      picture();
      pages();
      follow();
      if (wasm.webchat_clip(handle, words, 0))
        navigator.clipboard
          ?.writeText(take((ptr, cap) => wasm.webchat_clip(handle, ptr, cap)))
          .catch(() => {});
      if (wasm.webchat_pastes(handle) && !app.pasting) {
        app.pasting = true;
        Promise.resolve(navigator.clipboard?.readText())
          .catch(() => "")
          .then((text) => {
            app.pasting = false;
            lend(encode.encode(text ?? ""), (ptr, length) =>
              wasm.webchat_paste(handle, ptr, length),
            );
            app.step();
          });
      }
    },
    dark(on) {
      wasm.webchat_dark(handle, on ? 1 : 0);
      app.step();
    },
    insets(t, f) {
      if (t === top && f === foot) return;
      top = t;
      foot = f;
      wasm.webchat_insets(handle, t, f);
      app.step();
    },
  };
}

// The surface is what the keyboard leaves of the screen. Under it there is no home bar.
function fit() {
  const surface = document.getElementById("surface"),
    view = window.visualViewport;
  const safe = getComputedStyle(document.getElementById("safe"));
  const typing = !!view && innerHeight - view.height > 100;
  if (view) {
    surface.style.height = `${view.height}px`;
    surface.style.transform = view.offsetTop ? `translateY(${view.offsetTop}px)` : "";
  }
  app.insets(parseFloat(safe.paddingTop) || 0, typing ? 0 : parseFloat(safe.paddingBottom) || 0);
}

/** Opens the screen over the road `connect` answers. The page may then say what `onSettings` does. */
export async function open(connect) {
  const ready = fonts();
  const page = await start({ boot: booted(connect, ready), app, lends });
  // What was answered before this drew nothing yet.
  app.step = page.step;
  app.step();
  fit();
  for (const kind of ["resize", "scroll"]) window.visualViewport?.addEventListener(kind, fit);
  addEventListener("resize", fit);
  dark.addEventListener("change", (e) => app.dark(e.matches));
  document.documentElement.dataset.ready = "1";
  return app;
}
