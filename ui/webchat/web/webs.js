// The pages that are not ours (ui/kit/web.blood): a lead's Home, which an agent wrote. Each stands in a frame with no origin and
// no network (frame.html and its headers, web/src/build.ts), where the screen left its room. A finger stays the screen's, so
// it scrolls and coasts as everywhere: only a tap is told to the page. It tells back its height, a link the person tapped
// and what its Copy took, and those two only right after a tap.
const ROW = 12;
const OPENS = '<script id="opens"></script>'; // web.blood OPENS
const SLOP = 8;
const HOLD_MS = 450;
const TAP_MS = 1000;

// Runs inside the frame, before anything the page holds.
function bridge(folds) {
  const post = (said) => parent.postMessage(said, "*");
  addEventListener("message", (e) => {
    const at = e.data?.tap;
    if (e.source === parent && at) document.elementFromPoint(at[0], at[1])?.click();
  });
  document.addEventListener(
    "click",
    (e) => {
      const a = e.target.closest?.("a[href]");
      if (!a) return;
      e.preventDefault();
      post({ went: a.getAttribute("href") });
    },
    true,
  );
  // A frame has no clipboard of its own.
  document.execCommand = (what) =>
    what === "copy" && (post({ copy: String(getSelection()) }), true);
  const name = (d) => d.querySelector("summary")?.textContent ?? "";
  addEventListener("DOMContentLoaded", () => {
    const was = new Map(folds);
    for (const d of document.querySelectorAll("details"))
      if (was.has(name(d))) d.open = was.get(name(d));
    document.addEventListener(
      "toggle",
      () =>
        post({ folds: [...document.querySelectorAll("details")].map((d) => [name(d), d.open]) }),
      true,
    );
    let last = 0;
    const measure = () => {
      const tall = Math.ceil(document.body.getBoundingClientRect().height);
      if (tall !== last) post({ tall: (last = tall) });
    };
    new ResizeObserver(measure).observe(document.body);
    measure();
  });
}

let face;
const fonts = () =>
  (face ??= fetch("HostGrotesk.ttf")
    .then((r) => r.blob())
    .then(
      (blob) =>
        new Promise((done) => {
          const read = new FileReader();
          read.onload = () =>
            done(
              `<style>@font-face{font-family:'Host Grotesk';font-weight:100 900;src:url(${read.result})}</style>`,
            );
          read.readAsDataURL(blob);
        }),
    )
    .catch(() => ""));

export function webs(wasm, handle, lend, take, step) {
  const surface = document.getElementById("surface");
  const shown = new Map();
  const rows = wasm.blood_alloc(ROW * 8 * 8, 16) >>> 0;
  let tapped = 0,
    down = null;

  function load(one, rev) {
    one.rev = rev;
    const said = take((ptr, cap) => wasm.webchat_web_page(handle, one.slot, ptr, cap));
    one.opens = said.startsWith(OPENS);
    const frame = document.createElement("iframe");
    frame.setAttribute("sandbox", "allow-scripts");
    frame.setAttribute("scrolling", "no");
    frame.title = "Page";
    frame.style.cssText = "position:absolute;border:0;pointer-events:none;background:transparent";
    const old = one.frame;
    one.frame = frame;
    one.send = async () => {
      const head = `<!doctype html><meta name="viewport" content="width=device-width,initial-scale=1"><script>(${bridge})(${JSON.stringify(one.folds).replaceAll("<", "\\u003c")})</script>`;
      frame.contentWindow?.postMessage({ page: head + (await fonts()) + said }, "*");
      old?.remove();
    };
    frame.src = "frame.html";
    one.room.append(frame);
  }

  addEventListener("message", (e) => {
    for (const one of shown.values()) {
      if (e.source !== one.frame?.contentWindow) continue;
      const said = e.data ?? {};
      if (said.ready) void one.send();
      if (Number.isFinite(said.tall)) {
        wasm.webchat_web_says(handle, one.slot, said.tall);
        step();
      }
      if (Array.isArray(said.folds)) one.folds = said.folds;
      // A script of the page's says nothing of these by itself.
      if (performance.now() - tapped > TAP_MS) return;
      if (typeof said.went === "string" && one.opens) {
        tapped = 0;
        lend(new TextEncoder().encode(said.went), (ptr, length) =>
          wasm.webchat_web_went(handle, one.slot, ptr, length),
        );
        step();
      }
      if (typeof said.copy === "string") navigator.clipboard?.writeText(said.copy).catch(() => {});
    }
  });
  // Seen before the screen takes the touch for itself.
  document.addEventListener(
    "pointerdown",
    (e) => (down = [e.clientX, e.clientY, e.timeStamp]),
    true,
  );
  document.addEventListener(
    "pointerup",
    (e) => {
      if (
        !down ||
        Math.hypot(e.clientX - down[0], e.clientY - down[1]) > SLOP ||
        e.timeStamp - down[2] > HOLD_MS
      )
        return;
      for (const one of shown.values()) {
        const seen = one.room.getBoundingClientRect();
        if (
          one.room.hidden ||
          e.clientX < seen.left ||
          e.clientX > seen.right ||
          e.clientY < seen.top ||
          e.clientY > seen.bottom
        )
          continue;
        const at = one.frame.getBoundingClientRect();
        tapped = performance.now();
        one.frame.contentWindow?.postMessage(
          { tap: [e.clientX - at.left, e.clientY - at.top] },
          "*",
        );
      }
    },
    true,
  );

  /** After each frame of the screen: each page where its room is now. */
  return function place() {
    const count = wasm.webchat_webs(handle, rows, ROW * 8) >>> 0;
    const now = [...new Float64Array(wasm.memory.buffer, rows, count)];
    const there = new Set();
    for (let i = 0; i < now.length; i += ROW) {
      const [slot, rev, x, y, w, h, sx, sy, sw, sh, radius, covered] = now.slice(i, i + ROW);
      there.add(slot);
      let one = shown.get(slot);
      if (!one) {
        const room = document.createElement("div");
        room.style.cssText = "position:absolute;overflow:hidden;pointer-events:none";
        surface.append(room);
        one = { slot, room, folds: [] };
        shown.set(slot, one);
      }
      if (one.rev !== rev) load(one, rev);
      one.room.hidden = !!covered || sw <= 0 || sh <= 0;
      Object.assign(one.room.style, {
        left: `${sx}px`,
        top: `${sy}px`,
        width: `${sw}px`,
        height: `${sh}px`,
        borderRadius: `0 0 ${radius}px ${radius}px`,
      });
      for (const frame of one.room.children)
        Object.assign(frame.style, {
          left: `${x - sx}px`,
          top: `${y - sy}px`,
          width: `${w}px`,
          height: `${h}px`,
        });
    }
    for (const [slot, one] of shown)
      if (!there.has(slot)) {
        one.room.remove();
        shown.delete(slot);
      }
  };
}
