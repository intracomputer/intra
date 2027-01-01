// The pictures of the screens, read for them and painted at the size they stand in (ui/kit/afar.blood), and the large view of a chat's
// pictures and films. What is on the computer comes by `media`, which answers only for what the chat shows.
const FONTS = "url(fonts/)".slice(4, -1);
const KEPT = 24;
const FRAME_MS = 20_000;
const AT_ONCE = 4;

const bytesOf = (base64) => Uint8Array.from(atob(base64), (c) => c.charCodeAt(0));
const once = (target, good, bad) =>
  new Promise((yes, no) => {
    target.addEventListener(good, () => yes(target), { once: true });
    target.addEventListener(bad, () => no(new Error(bad)), { once: true });
  });
const pathOf = (src) =>
  src.startsWith("file://") ? decodeURIComponent(src.slice(7).replace(/^localhost/, "")) : src;

/** `media(chat, path, from, small)` asks the computer; `chat()` is the one on the screen. */
export function pictures({ media, chat }) {
  /** What was read, the newest last: `{ url, type }` of a picture, and of a film with its first frame, `poster`. */
  const read = new Map();
  const films = new Map();
  let worker;

  // Pieces of one picture come side by side; the first says how many there are.
  async function whole(id, path, first) {
    const parts = [bytesOf(first.data)];
    const step = parts[0].length;
    const count = Math.ceil(first.bytes / step);
    let next = 1;
    await Promise.all(
      Array.from({ length: AT_ONCE }, async () => {
        while (next < count) {
          const n = next++;
          parts[n] = bytesOf((await media(id, path, n * step)).data);
        }
      }),
    );
    return new Blob(parts, { type: first.mimeType });
  }

  /** The worker that hands a player its bytes, once it answers for this page. */
  const player = () =>
    (worker ??= (async () => {
      navigator.serviceWorker.addEventListener("message", async ({ data, ports: [port] }) => {
        const film = films.get(data?.film);
        if (!film) return port?.postMessage(null);
        try {
          const { bytes: size, data: piece } =
            data.from === 0 ? film.first : await media(film.id, film.path, data.from);
          const bytes = bytesOf(piece);
          port.postMessage({ bytes, size, type: film.first.mimeType }, [bytes.buffer]);
        } catch {
          port.postMessage(null);
        }
      });
      const answers = navigator.serviceWorker.controller
        ? null
        : once(navigator.serviceWorker, "controllerchange", "error");
      await navigator.serviceWorker.register("film.js");
      await answers;
    })().catch((error) => {
      worker = undefined;
      throw error;
    }));

  async function firstFrame(url) {
    const video = document.createElement("video");
    Object.assign(video, { muted: true, playsInline: true, preload: "auto", src: url });
    try {
      const there = once(video, "loadeddata", "error");
      // A phone on its own network loads no frame of a film that isn't asked to play.
      video.play().catch(() => {});
      await Promise.race([
        there,
        new Promise((_, no) => setTimeout(() => no(new Error("no frame came")), FRAME_MS)),
      ]);
      video.pause();
      return await createImageBitmap(video);
    } finally {
      video.removeAttribute("src");
      video.load();
    }
  }

  async function load(src) {
    if (src.startsWith("data:image/")) return { url: src, type: "image/" };
    const own = src.lastIndexOf("/file-icons/");
    if (own >= 0) return { url: FONTS + src.slice(own + 1), type: "image/svg+xml" };
    const path = pathOf(src);
    if (!/^(\/|[A-Za-z]:[\\/])/.test(path)) throw new Error("not a file of the computer");
    const id = chat();
    const first = await media(id, path, 0, true);
    if (first.mimeType.startsWith("image/"))
      return {
        url: URL.createObjectURL(await whole(id, path, first)),
        type: first.mimeType,
        ours: true,
        // The chat has a small copy; the picture itself comes when somebody looks closer.
        closer: first.copy && (() => media(id, path, 0).then((all) => whole(id, path, all))),
      };
    await player();
    const name = crypto.randomUUID();
    films.set(name, { id, path, first });
    const url = `/film/${name}`;
    return { url, type: first.mimeType, name, poster: await firstFrame(url).catch(() => null) };
  }

  const drop = ({ url, ours, name, poster }) => {
    if (ours) URL.revokeObjectURL(url);
    films.delete(name);
    poster?.close();
  };

  function get(src) {
    const had = read.get(src);
    const now = had ?? load(src);
    read.delete(src);
    read.set(src, now);
    if (had) return now;
    // One that failed is asked for again the next time.
    now.catch(() => read.get(src) === now && read.delete(src));
    for (const [old, was] of read) {
      if (read.size <= KEPT) break;
      if (old === showing) continue;
      read.delete(old);
      was.then(drop, () => {});
    }
    return now;
  }

  async function still(src) {
    const it = await get(src);
    if (it.poster) return [it.poster, it.poster.width, it.poster.height];
    if (it.type.startsWith("video/")) throw new Error("no frame");
    const img = new Image();
    img.src = it.url;
    await img.decode();
    // A drawing need not say how large it is.
    return [img, img.naturalWidth || 512, img.naturalHeight || 512];
  }

  /** The picture as it stands in its room of `w` by `h` points: what the window's own painter does (`ui.PictureFit`). */
  async function paint({ src, w, h, fit, part }, scale) {
    const [img, iw, ih] = await still(src);
    const [cw, ch] = [w, h].map((n) => Math.max(1, Math.min(4096, Math.round(n * scale))));
    const canvas = new OffscreenCanvas(cw, ch);
    const ctx = canvas.getContext("2d");
    ctx.imageSmoothingQuality = "high";
    if (fit === "part") {
      const [x, y, pw, ph] = part;
      ctx.drawImage(img, x * iw, y * ih, pw * iw, ph * ih, 0, 0, cw, ch);
    } else {
      const by = [cw / iw, ch / ih];
      const to =
        fit === "over"
          ? Math.max(...by)
          : Math.min(...by, fit === "own" ? scale : Number.POSITIVE_INFINITY);
      ctx.drawImage(img, (cw - iw * to) / 2, (ch - ih * to) / 2, iw * to, ih * to);
    }
    return { image: canvas.transferToImageBitmap(), w: Math.round(iw), h: Math.round(ih) };
  }

  // ---- Large ----

  let showing = null;
  let large = null;

  function build(items, index, closed) {
    const root = document.createElement("div");
    root.id = "large";
    root.setAttribute("role", "dialog");
    root.setAttribute("aria-modal", "true");
    const row = document.createElement("div");
    row.className = "row";
    const close = document.createElement("button");
    close.type = "button";
    close.setAttribute("aria-label", "Close");
    close.onclick = () => closed();
    const views = items.map((item) => {
      const view = document.createElement("div");
      view.className = "one";
      view.setAttribute("aria-label", item.name);
      row.append(view);
      return { view, item };
    });
    const fill = async ({ view, item }) => {
      if (view.dataset.is) return;
      view.dataset.is = "coming";
      try {
        const it = await get(item.src);
        const film = it.type.startsWith("video/");
        const el = document.createElement(film ? "video" : "img");
        if (film) Object.assign(el, { controls: true, playsInline: true });
        else el.alt = item.name;
        el.src = it.url;
        await (film ? once(el, "loadedmetadata", "error") : el.decode());
        if (!view.isConnected) return;
        view.replaceChildren(el);
        view.dataset.is = "here";
        if (film && current() === view) el.play().catch(() => {});
        if (!film) zooms(view, el, row);
        if (it.closer) void sharpen(view, el, it);
      } catch {
        const says = document.createElement("p");
        says.textContent = item.kind === "video" ? "Video unavailable" : "Image unavailable";
        view.replaceChildren(says);
        view.dataset.is = "none";
      }
    };
    /** The small copy stands until the picture itself can take its place. One the page can't draw, as a HEIC, leaves it. */
    const sharpen = async (view, el, it) => {
      let url;
      try {
        url = URL.createObjectURL(await it.closer());
        const sharp = new Image();
        sharp.src = url;
        await sharp.decode();
        if (view.isConnected) {
          el.src = url;
          await el.decode();
        }
      } catch {
        // The copy is still there to look at.
      } finally {
        if (url) URL.revokeObjectURL(url);
      }
    };
    const current = () => row.children[Math.round(row.scrollLeft / (row.clientWidth || 1))];
    const looked = () => {
      const now = current();
      showing = views.find(({ view }) => view === now)?.item.src ?? null;
      for (const { view } of views) if (view !== now) view.querySelector("video")?.pause();
      const n = views.findIndex(({ view }) => view === now);
      for (const one of [views[n], views[n + 1], views[n - 1]]) if (one) void fill(one);
    };
    row.addEventListener("scroll", looked, { passive: true });
    // The screen under it hears no key.
    root.addEventListener("keydown", (e) => {
      e.stopPropagation();
      if (e.key === "Escape") closed();
    });
    root.append(row, close);
    document.body.append(root);
    row.scrollLeft = index * row.clientWidth;
    looked();
    close.focus({ preventScroll: true });
    return root;
  }

  return {
    paint,
    /** Whether all of `items`, as `viewer.open` has them, are shown here. */
    shows: (items) => items.every(({ kind }) => kind === "image" || kind === "video"),
    open(items, index, closed) {
      large?.remove();
      large = build(items, index, closed);
    },
    get isOpen() {
      return large !== null;
    },
    close() {
      for (const video of large?.querySelectorAll("video") ?? []) {
        video.pause();
        video.removeAttribute("src");
        video.load();
      }
      large?.remove();
      large = showing = null;
    },
  };
}

/** Two fingers, or two taps, take a picture closer; one moves it while it is. */
function zooms(view, img, row) {
  const MOST = 6;
  let [by, x, y] = [1, 0, 0];
  let from = null;
  let tapped = 0;
  const set = (next, nx, ny) => {
    by = Math.min(MOST, Math.max(1, next));
    const [mx, my] = [
      (img.offsetWidth * by - view.clientWidth) / 2,
      (img.offsetHeight * by - view.clientHeight) / 2,
    ].map((n) => Math.max(0, n));
    x = Math.min(mx, Math.max(-mx, nx));
    y = Math.min(my, Math.max(-my, ny));
    img.style.setProperty("transform", `translate(${x}px, ${y}px) scale(${by})`);
    row.classList.toggle("near", by > 1);
  };
  const middle = (touches) => {
    const all = [...touches];
    const [cx, cy] = [innerWidth / 2, innerHeight / 2];
    const mx = all.reduce((n, t) => n + t.clientX, 0) / all.length - cx;
    const my = all.reduce((n, t) => n + t.clientY, 0) / all.length - cy;
    const apart =
      all.length > 1
        ? Math.hypot(all[0].clientX - all[1].clientX, all[0].clientY - all[1].clientY)
        : 0;
    return { mx, my, apart };
  };
  const begin = (e) => {
    from = e.touches.length ? { ...middle(e.touches), by, x, y, n: e.touches.length } : null;
  };
  view.addEventListener("touchstart", (e) => {
    img.classList.remove("moves");
    if (e.touches.length > 1) tapped = 0;
    begin(e);
  });
  view.addEventListener(
    "touchmove",
    (e) => {
      if (!from || (e.touches.length < 2 && by === 1)) return;
      if (e.cancelable) e.preventDefault();
      const now = middle(e.touches);
      const next =
        from.apart && now.apart
          ? Math.min(MOST, Math.max(1, (from.by * now.apart) / from.apart))
          : by;
      const grown = next / from.by;
      set(next, now.mx - (from.mx - from.x) * grown, now.my - (from.my - from.y) * grown);
    },
    { passive: false },
  );
  view.addEventListener("touchend", begin);
  view.addEventListener("click", (e) => {
    const twice = e.timeStamp - tapped < 300;
    tapped = twice ? 0 : e.timeStamp;
    if (!twice) return;
    img.classList.add("moves");
    if (by > 1) set(1, 0, 0);
    else set(2.5, -(e.clientX - innerWidth / 2) * 1.5, -(e.clientY - innerHeight / 2) * 1.5);
  });
}
