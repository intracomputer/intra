// A relay on this machine (Miniflare), with keys made for the run, and fake hosts and clients.
import { generateKeyPairSync, randomUUID, sign } from "node:crypto";
import { readFileSync } from "node:fs";
import net from "node:net";
import { Miniflare } from "miniflare";
import settings from "../cloudflare.config.ts";

const pair = () => generateKeyPairSync("ed25519");
export const keys = { one: pair(), two: pair() };
const KEYS = JSON.stringify(
  Object.fromEntries(
    Object.entries(keys).map(([kid, k]) => [kid, k.publicKey.export({ format: "jwk" }).x]),
  ),
);

/** `dials`: how many a minute, far more than live, as every test here is of one account. */
export async function relay(vars = {}, { persist, dials = 100_000 } = {}) {
  const script = new URL(
    "../.cloudflare/output/v1/workers/default/bundle/index.js",
    import.meta.url,
  );
  const { compatibilityDate, env, exports, name } = settings.worker;
  const texts = Object.fromEntries(
    Object.entries({ KEYS, ...vars }).map(([key, value]) => [key, { type: "text", value }]),
  );
  const mf = new Miniflare({
    cf: false,
    port: 0,
    resourcePersistencePath: persist,
    workers: [
      {
        config: {
          name,
          compatibilityDate,
          manifest: {
            mainModule: "index.js",
            modules: { "index.js": { type: "esm", contents: readFileSync(script, "utf8") } },
          },
          env: { ...env, ...texts, DIALS: { ...env.DIALS, simple: { limit: dials, period: 60 } } },
          exports,
        },
      },
    ],
  });
  const url = await mf.ready;
  return {
    url,
    evict: (session) =>
      mf.unsafeEvictDurableObject(name, "Session", { name: session, webSockets: "hibernate" }),
    stop: () => mf.dispose(),
  };
}

export const newSession = () => randomUUID();

const b64 = (value) =>
  Buffer.from(typeof value === "string" ? value : JSON.stringify(value)).toString("base64url");

export function token(claims, { kid = "one", key = keys[kid].privateKey, alg = "EdDSA" } = {}) {
  const now = Math.floor(Date.now() / 1000);
  const body = `${b64({ alg, kid })}.${b64({ sub: "account", iat: now, exp: now + 600, ...claims })}`;
  return `${body}.${sign(null, Buffer.from(body), key).toString("base64url")}`;
}

export const hostClaims = (session, epoch = 1, dev = "mac") => ({
  role: "host",
  sid: session,
  dev,
  epoch,
});
export const clientClaims = (session, dev = "phone") => ({ role: "client", sid: session, dev });

// 20 s: the local runtime sends a close frame at once but holds the connection 10 s more before "close" fires.
const within = (promise, what, ms = 20000) => {
  let timer;
  return Promise.race([
    promise,
    new Promise((_, no) => (timer = setTimeout(() => no(new Error(`no ${what}`)), ms))),
  ]).finally(() => clearTimeout(timer));
};

/** One connection. `next()` gives what arrived, in order: a control message as an object, a frame as a Buffer. */
export async function connect(url, session, jwt) {
  const socket = new WebSocket(new URL(`/v1/session/${session}`, url.href.replace("http", "ws")), [
    "intra.relay.v1",
    `intra.token.${jwt}`,
  ]);
  socket.binaryType = "arraybuffer";
  const inbox = [];
  const waiting = [];
  socket.onmessage = ({ data }) => {
    const message =
      data === "pong" ? data : typeof data === "string" ? JSON.parse(data) : Buffer.from(data);
    const take = waiting.shift();
    take ? take(message) : inbox.push(message);
  };
  const closed = new Promise((done) => socket.addEventListener("close", (e) => done(e.code)));
  await within(
    new Promise((yes, no) => {
      socket.onopen = yes;
      socket.onerror = () => no(new Error("refused"));
    }),
    "open",
  );
  return {
    socket,
    inbox,
    next: () =>
      inbox.length
        ? Promise.resolve(inbox.shift())
        : within(new Promise((done) => waiting.push(done)), "message"),
    closed: () => within(closed, "close"),
    send: (data) => socket.send(data),
    close: () => socket.close(1000),
  };
}

export const host = async (url, session, epoch, dev) =>
  connect(url, session, token(hostClaims(session, epoch, dev)));
export const client = async (url, session, dev) =>
  connect(url, session, token(clientClaims(session, dev)));

/** The frame a client sends: a number of its own, then the body. */
export function fromClient(ref, body) {
  const head = Buffer.alloc(4);
  head.writeUInt32BE(ref);
  return Buffer.concat([head, Buffer.from(body)]);
}
/** The frame a host sends: to one client, or to all with "". */
export const fromHost = (to, body) =>
  Buffer.concat([Buffer.from([to.length]), Buffer.from(to), Buffer.from(body)]);
/** A frame as a host gets it. */
export const read = (frame) => ({
  from: frame.subarray(1, 1 + frame[0]).toString(),
  body: frame.subarray(1 + frame[0]),
});

/** An upgrade done by hand: for the HTTP answer to a refusal, and for a reader that stops reading. */
export function upgrade(url, path, headers) {
  return within(
    new Promise((done, no) => {
      const socket = net.connect(Number(url.port), url.hostname, () => {
        const lines = {
          Host: url.host,
          Upgrade: "websocket",
          Connection: "Upgrade",
          "Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ==",
          "Sec-WebSocket-Version": "13",
          ...headers,
        };
        socket.write(
          `GET ${path} HTTP/1.1\r\n${Object.entries(lines)
            .map(([k, v]) => `${k}: ${v}\r\n`)
            .join("")}\r\n`,
        );
      });
      socket.on("error", no);
      socket.once("data", (data) => {
        socket.pause();
        const [head, body = ""] = data.toString().split("\r\n\r\n");
        done({ status: Number(head.split(" ")[1]), head, body, socket });
      });
    }),
    "answer",
  );
}
