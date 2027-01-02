// The road a screen's asks take when it runs as a page: the line to the hub (ui/webline/line.js), with what the window's line does
// on the desktop (ui/link): a stream or a standing read that breaks is said once and asked again; anything else is asked once.
// What an answer is: `deliver(id, kind, text)`, as ui/hub/road.blood reads it.

const OK = 0;
const EVENT = 1;
const FAILED = 2;
const REST_FIRST = 250;
const REST_MOST = 2000;
/** How many of the first rests a call waits for a line that is being made again, and a read of a file asks again. */
const PATIENCE = 32;
/** Asking the same again gets the same answer (ui/link/line.blood, `final`). */
const FINAL = ["-32602", "invalid", "-32003", "forbidden", "-32601", "contract"];

/** `others`: the account's other computers, for a page that reaches them itself: `line(id)` to one, and `list()`, what
 * `computers.list` answers. A route of another computer says which: "<id>/<route>". */
export function road(line, deliver, others) {
  const running = new Map();
  /** Whether it was ever up: before that, what is asked waits for the first line. */
  let was = false;

  const codeOf = (error) => String(error.data?.code ?? error.code);
  const failed = (id, code, message, field = "") =>
    deliver(id, FAILED, JSON.stringify({ code, message, field }));
  const refused = (id, error) => failed(id, codeOf(error), error.message, error.data?.field ?? "");
  const rest = (ms, signal) =>
    new Promise((done) => {
      const timer = setTimeout(done, ms);
      signal.addEventListener(
        "abort",
        () => {
          clearTimeout(timer);
          done();
        },
        { once: true },
      );
    });

  /** Whether the line is up, or comes up soon. Rests are counted, not time: a page nobody looks at stands still. */
  async function back(signal, to = line) {
    for (let n = 0; n < PATIENCE && to.state !== "up" && !signal.aborted; n++)
      await rest(REST_FIRST, signal);
    return to.state === "up" && !signal.aborted;
  }

  const listing = { state: "up", stopped: false, call: () => others.list() };

  /** The line a route goes by, and its name there. None: the account no longer has that computer. */
  function at(route) {
    if (others && route === "computers.list") return [listing, route];
    const cut = route.indexOf("/");
    if (cut < 0) return [line, route];
    return [others?.line(route.slice(0, cut)), route.slice(cut + 1)];
  }

  async function media(threadId, path, from, small = false) {
    const stays = new AbortController().signal;
    for (let n = 0; ; n++) {
      try {
        return await line.call("threads.media", { threadId, path, from, small });
      } catch (error) {
        if (error.name === "CallError" || line.stopped || n === 3) throw error;
        await back(stays);
      }
    }
  }

  async function follow(id, asked, input, signal) {
    const [to, route] = at(asked);
    if (!to) return failed(id, "unreachable", "Not sent: that computer is not connected");
    let told = false;
    let ms = REST_FIRST;
    while (!signal.aborted) {
      try {
        for await (const { event, data } of to.follow(
          route,
          { watch: true, ...input },
          { signal },
        )) {
          told = false;
          ms = REST_FIRST;
          deliver(id, EVENT, `${event}\n${JSON.stringify(data)}`);
        }
        if (signal.aborted) return;
        if (!told) failed(id, "unavailable", "Intra stopped answering");
      } catch (error) {
        if (signal.aborted || to.stopped) return;
        if (error.name === "CallError") {
          if (!told) refused(id, error);
          if (FINAL.includes(codeOf(error))) return;
        } else {
          // The line broke, which the page says itself, once for all. What is followed comes whole again with the next one.
          await rest(REST_FIRST, signal);
          continue;
        }
      }
      told = true;
      await rest(ms, signal);
      ms = Math.min(ms * 2, REST_MOST);
    }
  }

  /** A read a screen stands on (`standing`, `every`) is safe to ask again. Any other call is sent once, whatever becomes of it. */
  async function call(id, { route: asked, input, standing, every }, signal) {
    const [to, route] = at(asked);
    if (!to) return failed(id, "unreachable", "Not sent: that computer is not connected");
    let said;
    const say = (kind, text) => {
      if (every && said === `${kind}${text}`) return;
      said = `${kind}${text}`;
      deliver(id, kind, text);
    };
    while (!signal.aborted) {
      // It waits a little for a line that is being made again. Kept for longer it would be sent long after it was asked for.
      if (!standing && !every && was && !(await back(signal, to)))
        return (
          signal.aborted || failed(id, "unreachable", "Not sent: your computer is not connected")
        );
      try {
        const result = await to.call(route, input);
        if (signal.aborted) return;
        say(OK, JSON.stringify(result));
      } catch (error) {
        if (signal.aborted || to.stopped) return;
        if (error.name === "CallError")
          say(
            FAILED,
            JSON.stringify({
              code: codeOf(error),
              message: error.message,
              field: error.data?.field ?? "",
            }),
          );
        else if (standing || every) {
          await rest(REST_FIRST, signal);
          continue;
        } else if (error.unknown)
          return failed(
            id,
            "no_answer",
            "The connection dropped, so whether that happened is not known",
          );
        else return failed(id, "unreachable", "Not sent: your computer is not connected");
      }
      if (!every) return;
      await rest(every, signal);
    }
  }

  function outside({ id, route, input }) {
    if (route === "link.open") {
      const { url } = JSON.parse(input);
      if (/^https?:\/\//i.test(url))
        return (window.open(url, "_blank", "noopener,noreferrer"), deliver(id, OK, "null"));
    }
    failed(id, "unavailable", "This page cannot do that");
  }

  return {
    /**
     * Bytes of a picture or a film the chat `threadId` shows, from byte `from` on: `{ mimeType, data, bytes }`. `small`: of a large
     * picture a copy as large as a phone shows it in a chat, whole, with `copy: true`.
     */
    media,
    /** The line came up: from now on a call is not kept back for the next one. */
    up() {
      was = true;
    },
    ask(one) {
      const { id, what, route, input } = one;
      if (what === "stop") {
        running.get(id)?.abort();
        return running.delete(id);
      }
      if (what === "do") return outside(one);
      const stop = new AbortController();
      running.set(id, stop);
      if (what === "every") {
        const beat = () =>
          deliver(
            id,
            OK,
            JSON.stringify({ now: Date.now(), zone: -new Date().getTimezoneOffset() * 60 }),
          );
        beat();
        const timer = setInterval(beat, one.ms);
        return stop.signal.addEventListener("abort", () => clearInterval(timer));
      }
      if (what === "follow") follow(id, route, JSON.parse(input), stop.signal);
      else call(id, { ...one, input: JSON.parse(input) }, stop.signal);
    },
  };
}
