// The worker behind the films a chat shows. A player asks for the bytes it needs of `/film/<number>`; the page has them from the
// computer over its line, a piece at a time, so a long film starts at once and nothing of it is kept. Nothing else is touched.
addEventListener("install", () => skipWaiting());
addEventListener("activate", (e) => e.waitUntil(clients.claim()));
addEventListener("fetch", (e) => {
  const { origin, pathname } = new URL(e.request.url);
  if (origin === location.origin && pathname.startsWith("/film/"))
    e.respondWith(film(e, pathname.slice("/film/".length)));
});

async function film(e, id) {
  const page = await clients.get(e.clientId);
  const ask = (from) =>
    new Promise((yes, no) => {
      if (!page) return no(new Error("no page"));
      const { port1, port2 } = new MessageChannel();
      port1.onmessage = ({ data }) => (data ? yes(data) : no(new Error("not there")));
      page.postMessage({ film: id, from }, [port2]);
    });
  const range = /^bytes=(\d+)-(\d*)$/.exec(e.request.headers.get("range") ?? "");
  const from = range ? Number(range[1]) : 0;
  let first;
  try {
    first = await ask(from);
  } catch {
    return new Response(null, { status: 404 });
  }
  const { size, type } = first;
  if (from >= size)
    return new Response(null, { status: 416, headers: { "content-range": `bytes */${size}` } });
  const end = Math.min(range?.[2] ? Number(range[2]) + 1 : size, size);
  let at = from;
  // Each piece is as long as the first, but for the last. Two are on their way at once: on a phone's network each waits for the answer to
  // come all the way back, and one at a time is too slow for a sharp film.
  const step = first.bytes.length;
  const coming = [first];
  let asked = from + step;
  const more = () => {
    for (; coming.length < 2 && asked < end; asked += step) {
      const piece = ask(asked);
      piece.catch(() => {}); // Told when its turn comes, or never when the player left.
      coming.push(piece);
    }
  };
  const body = new ReadableStream(
    {
      async pull(out) {
        try {
          more();
          const { bytes } = await coming.shift();
          // Shorter than the others before the end: the file changed.
          if (!bytes.length || (bytes.length < step && at + bytes.length < end))
            throw new Error("it ended early");
          more();
          out.enqueue(bytes.subarray(0, end - at));
          at += bytes.length;
          if (at >= end) out.close();
        } catch (error) {
          out.error(error);
        }
      },
    },
    { highWaterMark: 0 },
  );
  return new Response(body, {
    status: range ? 206 : 200,
    headers: {
      "content-type": type,
      "content-length": `${end - from}`,
      "accept-ranges": "bytes",
      ...(range && { "content-range": `bytes ${from}-${end - 1}/${size}` }),
    },
  });
}
