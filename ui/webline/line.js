/**
 * A browser's end of the line to the person's hub, through the relay (relay/LINE.md). No dependencies; WebCrypto alone does
 * the cryptography. What the page shows is the page's: here is a key, a line, its calls and its streams.
 *
 *   const key = await ownKey();
 *   const line = new Line({ relay, session, hub, key, token: async () => jwt });
 *   await line.call("threads.list", {});
 *   for await (const { event, data } of line.follow("threads.read", { id, watch: true })) …
 */

const subtle = globalThis.crypto.subtle;
const encoder = new TextEncoder();
const decoder = new TextDecoder("utf-8", { fatal: true });
const NONE = new Uint8Array(0);

const VERSION = "intra.line.v1";
const PART = 1;
const LAST = 2;
const CLOSE = 3;
const CREDIT = 4;
const ASK = 5;
const PAIRED = 6;
const END = 7;

const HEAD = 9;
const MOST_PLAIN = 65_519;
const LINE_CREDIT = 1024 * 1024;
const MOST_ASKED = 16 * 1024 * 1024;
const MOST_CALLS = 64;
const MOST_MESSAGES = 2 ** 32;
/** Credit goes back in pieces of this much, so that it is no message of its own for every word. */
const OWED = 64 * 1024;

const ANSWER_MS = 10_000;
/** Without the relay for this long, and it is said: before that it is most often a phone changing networks. */
const LOST_MS = 5000;
const PING_MS = 30_000;
/** No answer to two pings: the network went without a word, as when a phone wakes in another place. */
const SILENT_MS = 75_000;
/** How long a line that was left alone has to answer before it is made again. */
const WAKE_MS = 1500;
const TOKEN_EARLY_MS = 120_000;
const MESSAGES_PER_SECOND = 90;
const BYTES_PER_SECOND = 3584 * 1024;
const BURST_SECONDS = 4;

// ---- Bytes ----

export function joined(...parts) {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const part of parts) {
    out.set(part, at);
    at += part.length;
  }
  return out;
}

export const toBase64url = (bytes) =>
  btoa(String.fromCharCode(...bytes))
    .replace(/\+/g, "-")
    .replace(/\//g, "_")
    .replace(/=+$/, "");

export const fromBase64url = (text) =>
  Uint8Array.from(atob(text.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));

// ---- Noise_IK_25519_AESGCM_SHA256, the client's half; the names are the specification's ----

const NAME = "Noise_IK_25519_AESGCM_SHA256";

const sha256 = async (bytes) => new Uint8Array(await subtle.digest("SHA-256", bytes));

async function hmac(key, bytes) {
  const made = await subtle.importKey("raw", key, { name: "HMAC", hash: "SHA-256" }, false, [
    "sign",
  ]);
  return new Uint8Array(await subtle.sign("HMAC", made, bytes));
}

async function agree(privateKey, theirs) {
  const peer = await subtle.importKey("raw", theirs, { name: "X25519" }, false, []);
  const shared = new Uint8Array(
    await subtle.deriveBits({ name: "X25519", public: peer }, privateKey, 256),
  );
  if (!shared.some((b) => b)) throw new Error("a key that is none");
  return shared;
}

async function stretched(ck, from) {
  const temp = await hmac(ck, from);
  const one = await hmac(temp, Uint8Array.of(1));
  return [one, await hmac(temp, joined(one, Uint8Array.of(2)))];
}

const aesKey = (raw) => subtle.importKey("raw", raw, "AES-GCM", false, ["encrypt", "decrypt"]);

function gcm(n, additionalData) {
  const iv = new Uint8Array(12);
  new DataView(iv.buffer).setBigUint64(4, BigInt(n));
  return { name: "AES-GCM", iv, additionalData, tagLength: 128 };
}

/** One way of a line that is up. What isn't exactly the next message fails, and the line is to end. */
class Way {
  constructor(key) {
    this.key = key;
    this.n = 0;
  }
  async seal(plain) {
    if (this.n >= MOST_MESSAGES) throw new Error("the line is used up");
    return new Uint8Array(await subtle.encrypt(gcm(this.n++, NONE), this.key, plain));
  }
  async open(sealed) {
    if (this.n >= MOST_MESSAGES) throw new Error("the line is used up");
    const plain = new Uint8Array(await subtle.decrypt(gcm(this.n, NONE), this.key, sealed));
    this.n++;
    return plain;
  }
}

/** SymmetricState. Every step answers a new one, so what turns out not to be the hub's answer changed nothing. */
class Mix {
  constructor(ck, h, key, n = 0) {
    Object.assign(this, { ck, h, key, n });
  }
  static async begin(prologue, hub) {
    const h = new Uint8Array(32);
    h.set(encoder.encode(NAME));
    return (await new Mix(h, h).hash(prologue)).hash(hub);
  }
  async hash(bytes) {
    return new Mix(this.ck, await sha256(joined(this.h, bytes)), this.key, this.n);
  }
  async mixKey(from) {
    const [ck, key] = await stretched(this.ck, from);
    return new Mix(ck, this.h, await aesKey(key));
  }
  async seal(plain) {
    const sealed = new Uint8Array(await subtle.encrypt(gcm(this.n, this.h), this.key, plain));
    return [await new Mix(this.ck, this.h, this.key, this.n + 1).hash(sealed), sealed];
  }
  async open(sealed) {
    const plain = new Uint8Array(await subtle.decrypt(gcm(this.n, this.h), this.key, sealed));
    return [await new Mix(this.ck, this.h, this.key, this.n + 1).hash(sealed), plain];
  }
  async split() {
    const [out, back] = await stretched(this.ck, NONE);
    return { out: new Way(await aesKey(out)), back: new Way(await aesKey(back)), hash: this.h };
  }
}

const newKey = (extractable = false) =>
  subtle.generateKey({ name: "X25519" }, extractable, ["deriveBits"]);
const rawPublic = async (publicKey) => new Uint8Array(await subtle.exportKey("raw", publicKey));

/**
 * `-> e, es, s, ss`: the first message, and how to read the answer (`<- e, ee, se`). `own` is `{ privateKey, publicKey }`, the
 * public one as bytes. A line's payload is empty. Only a test names `once`.
 */
export async function ask(prologue, own, hub, payload = NONE, once) {
  if (!once) {
    const made = await newKey();
    once = { privateKey: made.privateKey, publicKey: await rawPublic(made.publicKey) };
  }
  let key;
  let text;
  let mix = await (await Mix.begin(prologue, hub)).hash(once.publicKey);
  mix = await mix.mixKey(await agree(once.privateKey, hub));
  [mix, key] = await mix.seal(own.publicKey);
  mix = await mix.mixKey(await agree(own.privateKey, hub));
  [mix, text] = await mix.seal(payload);
  const answered = async (message) => {
    const theirs = message.slice(0, 32);
    let at = await mix.hash(theirs);
    at = await at.mixKey(await agree(once.privateKey, theirs));
    at = await at.mixKey(await agree(own.privateKey, theirs));
    const [last, said] = await at.open(message.slice(32));
    return { ...(await last.split()), said };
  };
  return { message: joined(once.publicKey, key, text), answered };
}

export function prologue(session, device) {
  return joined(
    ...[VERSION, session, device].flatMap((part) => [
      Uint8Array.of(part.length),
      encoder.encode(part),
    ]),
  );
}

// ---- The key ----

const settled = (request) =>
  new Promise((yes, no) => {
    request.onsuccess = () => yes(request.result);
    request.onerror = () => no(request.error);
  });

/** Does one thing to what this browser keeps: its own key, and the computer it paired with. */
async function inStore(database, mode, act) {
  const open = indexedDB.open(database, 1);
  open.onupgradeneeded = () => open.result.createObjectStore("keys");
  const db = await settled(open);
  try {
    return await settled(act(db.transaction("keys", mode).objectStore("keys")));
  } finally {
    db.close();
  }
}

/** This browser's own key, made once. Its private half can be used here and read by nobody, this page included. */
export async function ownKey(database = "intra-line") {
  const get = () => inStore(database, "readonly", (keys) => keys.get("own"));
  if (!(await get())) {
    const made = await newKey();
    const kept = { privateKey: made.privateKey, publicKey: await rawPublic(made.publicKey) };
    // Another tab may have made one meanwhile: the first stays.
    await inStore(database, "readwrite", (keys) => keys.add(kept, "own")).catch(() => {});
  }
  const own = await get();
  if (!own) throw new Error("this browser keeps no key");
  return own;
}

/** The computer this browser paired with, `{ session, hub }`, its public key pinned here; or undefined. */
export const pinned = (database = "intra-line") =>
  inStore(database, "readonly", (keys) => keys.get("hub"));
export const pin = ({ session, hub }, database = "intra-line") =>
  inStore(database, "readwrite", (keys) => keys.put({ session, hub }, "hub"));
/** The computer alone: the key stays, so that a computer lists this browser once. It opens nothing without the person's sign-in. */
export const forget = (database = "intra-line") =>
  inStore(database, "readwrite", (keys) => keys.delete("hub"));

// ---- Frames ----

export function frame(kind, call, bytes = NONE) {
  const head = new Uint8Array(HEAD);
  const view = new DataView(head.buffer);
  head[0] = kind;
  view.setUint32(1, call);
  view.setUint32(5, bytes.length);
  return joined(head, bytes);
}

export function* framesOf(plain) {
  const view = new DataView(plain.buffer, plain.byteOffset, plain.length);
  if (!plain.length) throw new Error("no frame");
  for (let at = 0; at < plain.length;) {
    if (plain.length - at < HEAD) throw new Error("half a frame");
    const length = view.getUint32(at + 5);
    const from = at + HEAD;
    if (plain.length - from < length) throw new Error("half a frame");
    yield {
      kind: plain[at],
      call: view.getUint32(at + 1),
      bytes: plain.subarray(from, from + length),
    };
    at = from + length;
  }
}

function creditOf(n) {
  const bytes = new Uint8Array(4);
  new DataView(bytes.buffer).setUint32(0, n);
  return bytes;
}

// ---- The line ----

/** The hub answered with an error of its own. */
export class CallError extends Error {
  constructor({ code, message, data }) {
    super(message);
    Object.assign(this, { name: "CallError", code, data });
  }
}

/**
 * No answer came. `unknown`: the call had left, so it may have happened; ask again only if that does no harm. Otherwise it was
 * never sent.
 */
export class LineError extends Error {
  constructor(message, unknown) {
    super(message);
    Object.assign(this, { name: "LineError", unknown });
  }
}

const wait = (ms) => new Promise((done) => setTimeout(done, ms));

/**
 * `state`: "connecting", "lost" (no token, or no relay: it is tried again), "away" (no hub is there), "silent" (one is there and does not answer to the key named here: another
 * key, or it hangs; it is tried again), "up", and for good "unpaired", "refused" (the hub doesn't let this browser in), "spent" (the relay's limit of the day), "ended" and
 * "closed"; `why` says more.
 */
export class Line {
  /**
   * `relay` its address (wss://…), `session` and `hub` (the public key) of the computer, `key` from `ownKey`, `token` gives a fresh
   * relay token each time it is asked. `name`: what this browser calls itself to a hub that doesn't know it yet, and `grant` gives what the
   * accounts service said of its key then; without a name it doesn't ask to be let in.
   * `changed` hears each state.
   */
  constructor({ relay, session, hub, key, token, name, grant, changed = () => {} }) {
    Object.assign(this, { relay, session, hub, key, token, name, grant, changed });
    this.state = "connecting";
    this.why = "";
    /** Calls by number: those of this line, and those that wait for one. */
    this.calls = new Map();
    this.waiting = [];
    this.tries = 0;
    /** When the relay was last there, or somebody last asked for another try. */
    this.seen = Date.now();
    this.bucket = {
      messages: MESSAGES_PER_SECOND * BURST_SECONDS,
      bytes: BYTES_PER_SECOND * BURST_SECONDS,
      at: Date.now(),
    };
    this.#run();
  }

  /** One answer. */
  async call(method, params = {}) {
    for await (const it of this.#open(method, params, false)) if ("result" in it) return it.result;
    throw new LineError("the hub ended the call without an answer", true);
  }

  /** Each `{ event, data }` of a stream, as they are taken: a slow reader stops its own stream and no other. `signal` ends it. */
  async *follow(method, params = {}, { signal } = {}) {
    for await (const it of this.#open(method, params, true, signal)) if ("event" in it) yield it;
  }

  close(why = "") {
    this.#stop("closed", why);
  }

  /**
   * The page is looked at again, or there is a network again: a line that broke meanwhile is made again at once, and one that only looks
   * whole is found out.
   */
  wake() {
    if (this.stopped) return;
    this.tries = 0;
    this.seen = Date.now();
    if (this.state === "lost") this.#say("connecting");
    if (this.resting) return this.resting();
    const { socket, heard } = this;
    if (!socket) return;
    const isOpen = socket.readyState === 1;
    if (isOpen) socket.send("ping");
    setTimeout(
      () => {
        if (this.socket !== socket || this.heard !== heard) return;
        this.hurries = true;
        this.drop();
      },
      WAKE_MS * (isOpen ? 1 : 3),
    );
  }

  // -- Calls --

  async *#open(method, params, events, signal) {
    const call = {
      method,
      params,
      events,
      inbox: [],
      parts: [],
      owed: 0,
      over: false,
      error: null,
      wake: () => {},
    };
    if (this.stopped) throw new LineError(this.why || `the line is ${this.state}`, false);
    const left = () => call.wake();
    signal?.addEventListener("abort", left);
    this.waiting.push(call);
    this.#pump();
    try {
      while (!signal?.aborted) {
        while (call.inbox.length) {
          const { message, bytes } = call.inbox.shift();
          this.#owe(call, bytes);
          if (message.error) throw new CallError(message.error);
          if ("result" in message) {
            yield { result: message.result };
            return;
          }
          if (events) yield { event: message.params.event, data: message.params.data };
        }
        if (call.error) throw call.error;
        if (call.over) return;
        // The parts of the next message were kept back while others waited to be read.
        const piled = call.piled ?? 0;
        call.piled = 0;
        this.#owe(call, piled);
        await new Promise((done) => (call.wake = done));
      }
    } finally {
      signal?.removeEventListener("abort", left);
      this.waiting = this.waiting.filter((one) => one !== call);
      if (this.calls.get(call.number) === call) {
        this.calls.delete(call.number);
        if (!call.over) this.#put(frame(CLOSE, call.number));
        this.#pump();
      }
    }
  }

  #owe(call, bytes) {
    call.owed += bytes;
    if (call.owed < OWED || call.over || this.calls.get(call.number) !== call) return;
    this.#put(frame(CREDIT, call.number, creditOf(call.owed)));
    call.owed = 0;
  }

  /** Every call that had left is now unknown. The others wait for the next line. */
  #break(why) {
    this.up = null;
    this.outbox = [];
    for (const call of this.calls.values()) {
      call.error = new LineError(`${why}: whether "${call.method}" happened is not known`, true);
      call.wake();
    }
    this.calls.clear();
  }

  get stopped() {
    return ["unpaired", "refused", "spent", "ended", "closed"].includes(this.state);
  }

  #stop(state, why) {
    if (this.stopped) return;
    this.#break(why || "the line was closed");
    this.#say(state, why);
    for (const call of this.waiting) {
      call.error = new LineError(why || "the line was closed", false);
      call.wake();
    }
    this.waiting = [];
    this.drop?.();
    this.stopping?.();
  }

  #say(state, why = "") {
    if (this.stopped || (this.state === state && this.why === why)) return;
    this.state = state;
    this.why = why;
    this.changed(state, why);
  }

  // -- The relay --

  async #run() {
    const stopping = new Promise((done) => (this.stopping = done));
    while (!this.stopped) {
      const began = Date.now();
      let code = 0;
      let why = "the relay doesn't answer";
      this.welcomed = false;
      try {
        code = await this.#connection();
      } catch (error) {
        why = error.message; // No token: the same as a connection that broke.
      }
      this.#break("the connection broke");
      if (this.stopped) return;
      if (code === 4002) return this.#stop("ended", "this device opened the line somewhere else");
      if (code === 4010) return this.#stop("spent", "the relay carried its most for today");
      if (this.welcomed) this.seen = Date.now();
      if (Date.now() - this.seen < LOST_MS) this.#say("connecting");
      else this.#say("lost", why);
      if (Date.now() - began > 60_000) this.tries = 0;
      const hurries = this.hurries;
      this.hurries = false;
      if (hurries) continue;
      await Promise.race([
        wait(this.#rest()),
        stopping,
        new Promise((done) => (this.resting = done)),
      ]);
      this.resting = null;
    }
  }

  /** 1, 2, 4, 8, 10 seconds, each half as long again or half of it by chance. No longer: nothing says that the network is back. */
  #rest() {
    return Math.min(10, 2 ** this.tries++) * 1000 * (0.5 + Math.random());
  }

  async #connection() {
    const token = await this.token();
    if (this.stopped) return 0;
    const { dev, exp } = JSON.parse(decoder.decode(fromBase64url(token.split(".")[1])));
    this.device = dev;
    const socket = new WebSocket(`${this.relay.replace(/\/$/, "")}/v1/session/${this.session}`, [
      "intra.relay.v1",
      `intra.token.${token}`,
    ]);
    socket.binaryType = "arraybuffer";
    this.socket = socket;
    this.asking = null;
    const fresh = { timer: 0 };
    const renewLater = (until) => {
      fresh.timer = setTimeout(
        async () => {
          try {
            const next = await this.token();
            if (socket.readyState !== 1) return;
            socket.send(JSON.stringify({ t: "token", token: next }));
            renewLater(JSON.parse(decoder.decode(fromBase64url(next.split(".")[1]))).exp);
          } catch {
            renewLater(Date.now() / 1000 + 140);
          }
        },
        Math.max(1000, until * 1000 - Date.now() - TOKEN_EARLY_MS),
      );
    };
    renewLater(exp);
    this.heard = Date.now();
    const pinging = setInterval(() => {
      if (Date.now() - this.heard > SILENT_MS) return this.socket === socket && this.drop();
      if (socket.readyState === 1) socket.send("ping");
    }, PING_MS);
    // A network that takes the connection and carries nothing would be waited for without end.
    const welcome = setTimeout(() => this.welcomed || this.drop(), ANSWER_MS);
    // One at a time and in order: each needs the counter of the one before.
    let turn = Promise.resolve();
    socket.onmessage = ({ data }) => {
      if (this.socket === socket) this.heard = Date.now();
      turn = turn
        .then(() => (this.socket === socket && !this.stopped ? this.#heard(data) : undefined))
        .catch(() => this.drop?.());
    };
    try {
      return await new Promise((done) => {
        socket.onclose = ({ code }) => done(code);
        socket.onerror = () => done(0);
        // Ended here: nobody waits for the other end to agree.
        this.drop = () => done(0);
      });
    } finally {
      clearTimeout(fresh.timer);
      clearInterval(pinging);
      clearTimeout(welcome);
      clearTimeout(this.late);
      this.socket = null;
      socket.close();
    }
  }

  async #heard(data) {
    if (typeof data !== "string") return this.#body(new Uint8Array(data));
    if (data === "pong") return;
    const it = JSON.parse(data);
    if (it.t === "welcome") this.welcomed = true;
    const here =
      it.t === "welcome" ? it.host?.here === true : it.t === "host" ? it.here === true : null;
    // What waited too long is of a line before, and says nothing of whether the hub is there now.
    if (it.t === "queued" || (it.t === "dropped" && it.reason === "full") || here === false) {
      this.asking = null;
      clearTimeout(this.late);
      this.#break("the hub went away");
      this.#say("away");
    }
    // Each time it is a new connection of the hub, which knows nothing of a line before.
    if (here) await this.#ask();
  }

  #give(body) {
    this.ref = ((this.ref ?? 0) + 1) >>> 0;
    const head = new Uint8Array(4);
    new DataView(head.buffer).setUint32(0, this.ref);
    this.socket?.send(joined(head, body));
  }

  async #ask() {
    this.#break("the hub has a new connection");
    if (this.stopped) return;
    this.#say("connecting");
    const socket = this.socket;
    const asking = await ask(prologue(this.session, this.device), this.key, this.hub);
    if (this.socket !== socket) return;
    this.asking = asking;
    this.#give(asking.message);
    this.#expect();
  }

  /** The hub says its next word in time, or it is silent and all begins anew. */
  #expect() {
    const socket = this.socket;
    clearTimeout(this.late);
    this.late = setTimeout(() => {
      if (this.socket !== socket) return;
      this.#say("silent");
      this.drop();
    }, ANSWER_MS);
  }

  async #body(body) {
    if (this.asking) {
      let met;
      try {
        met = await this.asking.answered(body);
      } catch {
        return; // Of a line before, or nobody's.
      }
      this.asking = null;
      clearTimeout(this.late);
      return this.#met(met);
    }
    if (!this.up) return;
    try {
      const plain = await this.up.back.open(body);
      for (const one of framesOf(plain)) await this.#frame(one);
    } catch {
      // Changed, replayed, out of order, or one is missing. A new handshake, on a new connection.
      this.#break("the line broke");
      this.drop?.();
    }
  }

  async #met({ out, back, said }) {
    if (said.length !== 1 || said[0] > 1) throw new Error("no answer of ours");
    this.up = { out, back, asked: 0, owed: 0, paired: said[0] === 0 };
    this.outbox = [];
    if (this.up.paired) {
      // The hub counts on nothing before a message of ours opens.
      this.#put(frame(CREDIT, 0, creditOf(0)));
      return this.#joined();
    }
    if (!this.name) return this.#stop("unpaired", "the hub doesn't know this device");
    this.#put(frame(ASK, 0, joined(fromBase64url(this.grant()), encoder.encode(this.name))));
    this.#expect();
  }

  #joined() {
    clearTimeout(this.late);
    this.up.paired = true;
    this.#say("up");
    return this.#pump();
  }

  #frame({ kind, call: number, bytes }) {
    if (kind === END)
      return this.#stop(this.up.paired ? "ended" : "refused", decoder.decode(bytes));
    if (!this.up.paired && kind === PAIRED) return this.#joined();
    if (!this.up.paired) throw new Error("not yet");
    const call = this.calls.get(number);
    if (kind === CLOSE) {
      if (!call) return;
      call.over = true;
      this.calls.delete(number);
      call.wake();
      return this.#pump();
    }
    if (kind !== PART && kind !== LAST) throw new Error("no such frame");
    this.up.owed += bytes.length;
    if (this.up.owed >= OWED) {
      this.#put(frame(CREDIT, 0, creditOf(this.up.owed)));
      this.up.owed = 0;
    }
    if (!call) return; // Closed here meanwhile.
    call.parts.push(bytes.slice());
    if (kind === PART) {
      // A message longer than the credit has to come all the same, unless others wait to be read.
      call.piled = (call.piled ?? 0) + bytes.length;
      if (!call.inbox.length) {
        this.#owe(call, call.piled);
        call.piled = 0;
      }
      return;
    }
    const message = JSON.parse(decoder.decode(joined(...call.parts)));
    call.parts = [];
    call.inbox.push({ message, bytes: bytes.length + (call.piled ?? 0) });
    call.piled = 0;
    call.wake();
  }

  // -- Out --

  #put(bytes) {
    if (!this.up) return;
    this.outbox.push(bytes);
    this.#pump();
  }

  /** Lets waiting calls go, then seals what there is, as much at a time as the relay lets through. */
  async #pump() {
    if (this.state === "up") {
      while (this.waiting.length && this.calls.size < MOST_CALLS) {
        const call = this.waiting.shift();
        const text = encoder.encode(
          JSON.stringify({ jsonrpc: "2.0", id: 1, method: call.method, params: call.params }),
        );
        if (text.length > MOST_ASKED) {
          call.error = new LineError("this is too large to send", false);
          call.wake();
          continue;
        }
        call.number = ++this.up.asked;
        this.calls.set(call.number, call);
        const most = MOST_PLAIN - HEAD;
        for (let at = 0; at < text.length; at += most)
          this.outbox.push(
            frame(at + most < text.length ? PART : LAST, call.number, text.subarray(at, at + most)),
          );
      }
    }
    if (this.pumping) return;
    this.pumping = true;
    try {
      while (this.up && this.outbox.length) {
        const { up, socket } = this;
        const pause = this.#pause();
        if (pause || socket.bufferedAmount > LINE_CREDIT) {
          await wait(pause || 50);
          continue;
        }
        const some = [this.outbox.shift()];
        let n = some[0].length;
        while (this.outbox.length && n + this.outbox[0].length <= MOST_PLAIN) {
          n += this.outbox[0].length;
          some.push(this.outbox.shift());
        }
        const sealed = await up.out.seal(joined(...some));
        if (this.up !== up || this.socket !== socket) continue;
        this.bucket.messages -= 1;
        this.bucket.bytes -= sealed.length + 4;
        this.#give(sealed);
      }
    } catch {
      this.drop?.();
    } finally {
      this.pumping = false;
    }
  }

  /** How long to wait until the relay takes another message, in ms. */
  #pause() {
    const now = Date.now();
    const seconds = (now - this.bucket.at) / 1000;
    this.bucket.at = now;
    this.bucket.messages = Math.min(
      MESSAGES_PER_SECOND * BURST_SECONDS,
      this.bucket.messages + seconds * MESSAGES_PER_SECOND,
    );
    this.bucket.bytes = Math.min(
      BYTES_PER_SECOND * BURST_SECONDS,
      this.bucket.bytes + seconds * BYTES_PER_SECOND,
    );
    if (this.bucket.messages >= 1 && this.bucket.bytes >= MOST_PLAIN) return 0;
    return 100;
  }
}
