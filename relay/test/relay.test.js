// Black box: fake hosts and clients against the Worker running here. Run with `npm test`.
import assert from "node:assert/strict";
import { generateKeyPairSync } from "node:crypto";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before, describe, test } from "node:test";
import { setTimeout as sleep } from "node:timers/promises";
import {
  client,
  clientClaims,
  connect,
  fromClient,
  fromHost,
  host,
  hostClaims,
  newSession,
  read,
  relay,
  token,
  upgrade,
} from "./harness.js";

const KiB = 1024;
let r;
before(async () => (r = await relay()));
after(() => r.stop());

/** A host and a client in one session, with the greetings read. */
async function pairUp(on = r) {
  const session = newSession();
  const h = await host(on.url, session);
  assert.deepEqual(await h.next(), { t: "welcome", clients: [] });
  const c = await client(on.url, session);
  assert.deepEqual(await c.next(), { t: "welcome", host: { here: true, epoch: 1 } });
  assert.deepEqual(await h.next(), { t: "client", id: "phone", here: true });
  return { session, h, c };
}

/** A client alone: its host is away. */
async function alone(on = r, session = newSession()) {
  const c = await client(on.url, session);
  assert.deepEqual(await c.next(), { t: "welcome", host: { here: false } });
  return { session, c };
}

// Side by side: every test has a session of its own.
describe("relay", { concurrency: true }, () => {
  describe("passing", { concurrency: true }, () => {
    test("both ways, bytes untouched", async () => {
      const { h, c } = await pairUp();
      const body = Buffer.from([0, 255, 1, 128, 10]);
      c.send(fromClient(1, body));
      assert.deepEqual(read(await h.next()), { from: "phone", body });
      h.send(fromHost("phone", body));
      assert.deepEqual(await c.next(), body);
    });

    test("two clients are kept apart, and one frame can go to all", async () => {
      const { session, h, c } = await pairUp();
      const other = await client(r.url, session, "laptop");
      await other.next();
      assert.deepEqual(await h.next(), { t: "client", id: "laptop", here: true });

      c.send(fromClient(1, "from phone"));
      other.send(fromClient(1, "from laptop"));
      const got = [read(await h.next()), read(await h.next())]
        .map((f) => `${f.from}: ${f.body}`)
        .sort();
      assert.deepEqual(got, ["laptop: from laptop", "phone: from phone"]);

      h.send(fromHost("laptop", "for laptop"));
      h.send(fromHost("", "for all"));
      assert.equal(String(await other.next()), "for laptop");
      assert.equal(String(await other.next()), "for all");
      assert.equal(String(await c.next()), "for all");
    });

    test("each side learns when the other comes and goes", async () => {
      const { session, h, c } = await pairUp();
      h.close();
      assert.deepEqual(await c.next(), { t: "host", here: false });
      const back = await host(r.url, session, 2);
      assert.deepEqual(await back.next(), { t: "welcome", clients: ["phone"] });
      assert.deepEqual(await c.next(), { t: "host", here: true, epoch: 2 });
      c.close();
      assert.deepEqual(await back.next(), { t: "client", id: "phone", here: false });
    });

    test("a device's new connection replaces its old one", async () => {
      const { session, h, c } = await pairUp();
      const again = await client(r.url, session);
      assert.equal(await c.closed(), 4002);
      assert.deepEqual(await h.next(), { t: "client", id: "phone", here: true });
      h.send(fromHost("phone", "hello"));
      await again.next();
      assert.equal(String(await again.next()), "hello");
    });

    test("ping is answered", async () => {
      const { c } = await alone();
      c.send("ping");
      assert.equal(await c.next(), "pong");
    });
  });

  describe("tokens", { concurrency: true }, () => {
    const refused = async (session, jwt, status, error) => {
      const answer = await upgrade(r.url, `/v1/session/${session}`, {
        "Sec-WebSocket-Protocol": `intra.relay.v1, intra.token.${jwt}`,
      });
      answer.socket.destroy();
      assert.equal(answer.status, status);
      assert.match(answer.body, new RegExp(error));
    };

    test("wrong ones are refused", async () => {
      const session = newSession();
      const claims = clientClaims(session);
      const now = Math.floor(Date.now() / 1000);
      const stranger = generateKeyPairSync("ed25519").privateKey;
      const [head, , signature] = token(claims).split(".");
      const [, otherBody] = token({ ...claims, dev: "intruder" }).split(".");
      for (const bad of [
        "nonsense",
        token(claims, { key: stranger }),
        token(claims, { kid: "three", key: stranger }),
        token(claims, { alg: "none" }),
        `${head}.${otherBody}.${signature}`,
        token({ ...claims, exp: now + 3600 }),
        token({ ...claims, iat: undefined }),
        token({ ...claims, role: "admin" }),
        token({ ...hostClaims(session), epoch: undefined }),
        token({ ...claims, dev: "a b" }),
      ])
        await refused(session, bad, 401, "bad_token");
      await refused(session, token({ ...claims, iat: now - 700, exp: now - 100 }), 401, "expired");
      await refused(newSession(), token(claims), 403, "wrong_session");
    });

    test("every configured key works", async () => {
      const session = newSession();
      const c = await connect(r.url, session, token(clientClaims(session), { kid: "two" }));
      assert.equal((await c.next()).t, "welcome");
    });

    test("no token in the URL, and only the protocol's name is echoed", async () => {
      const session = newSession();
      const jwt = token(clientClaims(session));
      const inUrl = await upgrade(r.url, `/v1/session/${session}?token=${jwt}`, {});
      assert.equal(inUrl.status, 401);
      const good = await upgrade(r.url, `/v1/session/${session}`, {
        "Sec-WebSocket-Protocol": `intra.relay.v1, intra.token.${jwt}`,
      });
      assert.equal(good.status, 101);
      assert.match(good.head, /sec-websocket-protocol: intra\.relay\.v1\r?$/im);
      assert.ok(!good.head.includes(jwt));
      inUrl.socket.destroy();
      good.socket.destroy();
    });

    test("an expired connection ends, and gives and gets nothing", async () => {
      const session = newSession();
      const h = await host(r.url, session);
      await h.next();
      const exp = Math.floor(Date.now() / 1000) + 2;
      const c = await connect(r.url, session, token({ ...clientClaims(session), exp }));
      await c.next();
      await h.next();
      await sleep(exp * 1000 - Date.now() + 100);
      h.send(fromHost("phone", "too late"));
      assert.equal(await c.closed(), 4001);
      assert.deepEqual(c.inbox, []);
      assert.deepEqual(await h.next(), { t: "client", id: "phone", here: false });
    });

    test("a fresh token sent in time keeps the connection", async () => {
      const session = newSession();
      const exp = Math.floor(Date.now() / 1000) + 2;
      const c = await connect(r.url, session, token({ ...clientClaims(session), exp }));
      await c.next();
      c.send(JSON.stringify({ t: "token", token: token(clientClaims(session)) }));
      assert.equal((await c.next()).t, "token");
      await sleep(exp * 1000 - Date.now() + 100);
      c.send(fromClient(1, "still here"));
      assert.deepEqual(await c.next(), { t: "queued", ref: 1 });
    });

    test("a fresh token for another device or session ends it", async () => {
      const changes = [{ dev: "other" }, { sid: newSession() }, { sub: "someone" }];
      const codes = changes.map(async (change) => {
        const { session, c } = await alone();
        c.send(
          JSON.stringify({ t: "token", token: token({ ...clientClaims(session), ...change }) }),
        );
        return c.closed();
      });
      assert.deepEqual(await Promise.all(codes), [4001, 4001, 4001]);
    });
  });

  describe("leases", { concurrency: true }, () => {
    test("a higher epoch replaces the host; a stale one is refused", async () => {
      const { session, h, c } = await pairUp();
      const newer = await host(r.url, session, 2, "sandbox");
      assert.equal(await h.closed(), 4003);
      assert.deepEqual(await newer.next(), { t: "welcome", clients: ["phone"] });
      assert.deepEqual(await c.next(), { t: "host", here: true, epoch: 2 });

      const stale = [
        [1, "mac"],
        [1, "sandbox"],
        [2, "mac"],
      ].map(async ([epoch, dev]) => (await host(r.url, session, epoch, dev)).closed());
      assert.deepEqual(await Promise.all(stale), [4004, 4004, 4004]);
      c.send(fromClient(1, "to the new one"));
      assert.equal(String(read(await newer.next()).body), "to the new one");

      // The same device may come back with the same lease.
      const back = await host(r.url, session, 2, "sandbox");
      assert.equal(await newer.closed(), 4002);
      assert.equal((await back.next()).t, "welcome");
    });

    test("a host may raise its epoch with a fresh token, never lower it", async () => {
      const { session, h, c } = await pairUp();
      h.send(JSON.stringify({ t: "token", token: token(hostClaims(session, 5)) }));
      assert.equal((await h.next()).t, "token");
      assert.deepEqual(await c.next(), { t: "host", here: true, epoch: 5 });
      h.send(JSON.stringify({ t: "token", token: token(hostClaims(session, 4)) }));
      assert.equal(await h.closed(), 4004);
      assert.equal(await (await host(r.url, session, 4)).closed(), 4004);
    });

    test("a host of another account is refused, whatever its epoch", async () => {
      const { session, h, c } = await pairUp();
      const other = await connect(
        r.url,
        session,
        token({ ...hostClaims(session, 9), sub: "someone" }),
      );
      assert.equal(await other.closed(), 4001);
      c.send(fromClient(1, "still ours"));
      assert.equal(String(read(await h.next()).body), "still ours");
      const guest = await connect(
        r.url,
        session,
        token({ ...clientClaims(session, "guest"), sub: "someone" }),
      );
      assert.equal((await guest.next()).t, "welcome");
    });

    test("a host that stops pinging is gone, one that pings stays", async () => {
      const quick = await relay({ HOST_SILENCE_SECONDS: "1" });
      try {
        const session = newSession();
        const h = await host(quick.url, session);
        const c = await client(quick.url, session);
        await h.next();
        await h.next();
        await c.next();
        await sleep(700);
        h.send("ping");
        assert.equal(await h.next(), "pong");
        await sleep(700);
        c.send(fromClient(1, "heard"));
        assert.equal(String(read(await h.next()).body), "heard");
        await sleep(1200);
        c.send(fromClient(2, "kept"));
        assert.deepEqual(await c.next(), { t: "host", here: false });
        assert.deepEqual(await c.next(), { t: "queued", ref: 2 });
        const back = await host(quick.url, session);
        await back.next();
        assert.equal(String(read(await back.next()).body), "kept");
      } finally {
        await quick.stop();
      }
    });

    test("the highest epoch is remembered with nobody there", async () => {
      const session = newSession();
      const h = await host(r.url, session, 7);
      await h.next();
      h.close();
      await h.closed();
      await r.evict(session);
      assert.equal(await (await host(r.url, session, 6)).closed(), 4004);
    });
  });

  describe("the queue", { concurrency: true }, () => {
    test("frames wait for the host and arrive once, in order", async () => {
      const { session, c } = await alone();
      for (const n of [1, 2, 3]) c.send(fromClient(n, `frame ${n}`));
      for (const n of [1, 2, 3]) assert.deepEqual(await c.next(), { t: "queued", ref: n });
      const h = await host(r.url, session);
      await h.next();
      for (const n of [1, 2, 3]) assert.equal(String(read(await h.next()).body), `frame ${n}`);
      assert.deepEqual(await c.next(), { t: "host", here: true, epoch: 1 });
      h.close();
      await h.closed();
      const next = await host(r.url, session, 2);
      await next.next();
      c.send(fromClient(4, "frame 4"));
      assert.equal(String(read(await next.next()).body), "frame 4", "nothing came twice");
    });

    test("holds 256 frames; the next is refused", async () => {
      // Its own relay: more than the normal rates let through at once.
      const fast = await relay({
        CONNECTION_MESSAGES_PER_SECOND: "1000",
        SESSION_MESSAGES_PER_SECOND: "1000",
      });
      try {
        const { session, c } = await alone(fast);
        for (let n = 1; n <= 257; n++) c.send(fromClient(n, "x"));
        for (let n = 1; n <= 256; n++) assert.deepEqual(await c.next(), { t: "queued", ref: n });
        assert.deepEqual(await c.next(), { t: "dropped", refs: [257], reason: "full" });
        const h = await host(fast.url, session);
        await h.next();
        for (let n = 1; n <= 256; n++) await h.next();
      } finally {
        await fast.stop();
      }
    });

    test("holds 1 MiB; a whole one reaches the host", async () => {
      const { session, c } = await alone();
      const big = Buffer.alloc(256 * KiB - 4, 7);
      for (let n = 1; n <= 4; n++) c.send(fromClient(n, big));
      for (let n = 1; n <= 4; n++) assert.deepEqual(await c.next(), { t: "queued", ref: n });
      c.send(fromClient(5, Buffer.alloc(17)));
      assert.deepEqual(await c.next(), { t: "dropped", refs: [5], reason: "full" });
      const h = await host(r.url, session);
      await h.next();
      for (let n = 1; n <= 4; n++) assert.ok(read(await h.next()).body.equals(big));
    });

    test("what waits too long is dropped and said, now or on return", async () => {
      const brief = await relay({ QUEUE_SECONDS: "1" });
      try {
        const { session, c } = await alone(brief);
        c.send(fromClient(1, "a"));
        await c.next();
        assert.deepEqual(await c.next(), { t: "dropped", refs: [1], reason: "expired" });

        c.send(fromClient(2, "b"));
        await c.next();
        c.close();
        await c.closed();
        await sleep(1500);
        const back = await client(brief.url, session);
        assert.equal((await back.next()).t, "welcome");
        assert.deepEqual(await back.next(), { t: "dropped", refs: [2], reason: "expired" });
        const h = await host(brief.url, session);
        await h.next();
        back.send(fromClient(3, "c"));
        assert.equal(String(read(await h.next()).body), "c", "what expired never arrives");
      } finally {
        await brief.stop();
      }
    });
  });

  describe("abuse", { concurrency: true }, () => {
    test("a frame may be 256 KiB and no more", async () => {
      const { h, c } = await pairUp();
      c.send(fromClient(1, Buffer.alloc(256 * KiB - 4)));
      assert.equal(read(await h.next()).body.length, 256 * KiB - 4);
      c.send(Buffer.alloc(256 * KiB + 1));
      assert.equal(await c.closed(), 1009);
    });

    test("what makes no sense closes the connection", async () => {
      const codes = ["hello", '{"t":"nope"}', Buffer.from([1, 2])].map(async (bad) => {
        const { c } = await alone();
        c.send(bad);
        return c.closed();
      });
      assert.deepEqual(await Promise.all(codes), [4008, 4008, 4008]);
      const { h } = await pairUp();
      h.send(Buffer.from([9, 1]));
      assert.equal(await h.closed(), 4008);
    });

    test("32 clients and no more", async () => {
      const session = newSession();
      const all = [];
      for (let n = 0; n < 32; n++) all.push(await client(r.url, session, `c${n}`));
      assert.equal(await (await client(r.url, session, "c32")).closed(), 4005);
      const again = await client(r.url, session, "c0"); // one that is already in may come back
      assert.equal((await again.next()).t, "welcome");
    });

    test("a connection and a session have rates", async () => {
      const slow = await relay({
        CONNECTION_MESSAGES_PER_SECOND: "2",
        SESSION_MESSAGES_PER_SECOND: "3",
      });
      try {
        const { session, h, c } = await pairUp(slow);
        for (let n = 0; n < 11; n++) c.send(fromClient(n, "x")); // 10 fit in a burst
        assert.equal(await c.closed(), 4007);

        // The session allows 15: 11 are spent. Another client gets a few, not its own 10.
        const other = await client(slow.url, session, "laptop");
        for (let n = 0; n < 8; n++) other.send(fromClient(n, "y"));
        assert.equal(await other.closed(), 4007);
        // The host is held to its own rate only.
        h.send(fromHost("", "still here"));
        h.send("ping");
        let got;
        do got = await h.next();
        while (got !== "pong");
      } finally {
        await slow.stop();
      }
    });

    test("one account dials so often a minute, and another is not kept out by it", async () => {
      const few = await relay({}, { dials: 3 });
      try {
        const session = newSession();
        const dial = async (sub) => {
          const { status, socket } = await upgrade(few.url, `/v1/session/${session}`, {
            "Sec-WebSocket-Protocol": `intra.relay.v1, intra.token.${token({ ...clientClaims(session), sub })}`,
          });
          socket.destroy();
          return status;
        };
        const got = [];
        for (let n = 0; n < 5; n++) got.push(await dial("busy"));
        assert.deepEqual(got, [101, 101, 101, 429, 429]);
        assert.equal(await dial("other"), 101);
      } finally {
        await few.stop();
      }
    });

    test("bytes have a rate too", async () => {
      const slow = await relay({ CONNECTION_BYTES_PER_SECOND: "1000" });
      try {
        const { c } = await alone(slow);
        c.send(fromClient(1, Buffer.alloc(6000)));
        assert.equal(await c.closed(), 4007);
      } finally {
        await slow.stop();
      }
    });

    test("a session has so much a day, both ends hear it, and nobody gets in before the next", async () => {
      const small = await relay({ SESSION_BYTES_PER_DAY: "10000" });
      try {
        const { session, h, c } = await pairUp(small);
        c.send(fromClient(1, Buffer.alloc(6000)));
        assert.equal(read(await h.next()).body.length, 6000);
        h.send(fromHost("phone", Buffer.alloc(6000)));
        assert.equal(await c.closed(), 4010);
        assert.equal(await h.closed(), 4010);
        assert.equal(await (await client(small.url, session)).closed(), 4010);
        assert.equal(await (await host(small.url, session)).closed(), 4010);
        // Another session has its own.
        await pairUp(small);
      } finally {
        await small.stop();
      }
    });

    test("a reader that stops is closed, not buffered for", async () => {
      const fast = await relay({
        CONNECTION_BYTES_PER_SECOND: "100000000",
        SESSION_BYTES_PER_SECOND: "100000000",
      });
      try {
        const session = newSession();
        const h = await host(fast.url, session);
        await h.next();
        const jwt = token(clientClaims(session));
        const stuck = await upgrade(fast.url, `/v1/session/${session}`, {
          "Sec-WebSocket-Protocol": `intra.relay.v1, intra.token.${jwt}`,
        });
        await h.next(); // the client is here
        const frame = fromHost("phone", Buffer.alloc(200 * KiB));
        let gone;
        for (let n = 0; n < 200 && !gone; n++) {
          h.send(frame);
          await sleep(5);
          gone = h.inbox.shift();
        }
        assert.deepEqual(gone ?? (await h.next()), { t: "client", id: "phone", here: false });
        stuck.socket.destroy();
      } finally {
        await fast.stop();
      }
    });
  });

  describe("hibernation and eviction", { concurrency: true }, () => {
    test("connections, their claims and the queue outlive the object's memory", async () => {
      const { session, h, c } = await pairUp();
      await r.evict(session);
      c.send(fromClient(1, "after"));
      assert.deepEqual(read(await h.next()), { from: "phone", body: Buffer.from("after") });
      h.send(fromHost("phone", "back"));
      assert.equal(String(await c.next()), "back");

      h.close();
      assert.deepEqual(await c.next(), { t: "host", here: false });
      c.send(fromClient(2, "kept"));
      assert.deepEqual(await c.next(), { t: "queued", ref: 2 });
      await r.evict(session);
      const again = await host(r.url, session, 2);
      await again.next();
      assert.equal(String(read(await again.next()).body), "kept");
    });

    test("an eviction really drops memory (the rate bucket starts full)", async () => {
      const slow = await relay({ CONNECTION_MESSAGES_PER_SECOND: "1" });
      try {
        const { session, c } = await alone(slow);
        for (let n = 1; n <= 5; n++) c.send(fromClient(n, "x"));
        for (let n = 1; n <= 5; n++) await c.next();
        await slow.evict(session);
        c.send(fromClient(6, "x"));
        assert.deepEqual(await c.next(), { t: "queued", ref: 6 });
      } finally {
        await slow.stop();
      }
    });

    test("the queue and the lease outlive a restart of the whole relay", async () => {
      const dir = mkdtempSync(join(tmpdir(), "relay-"));
      const session = newSession();
      try {
        let on = await relay({}, { persist: dir });
        const h = await host(on.url, session, 3);
        await h.next();
        h.close();
        await h.closed();
        const { c } = await alone(on, session);
        c.send(fromClient(1, "survives"));
        await c.next();
        await on.stop();

        on = await relay({}, { persist: dir });
        assert.equal(await (await host(on.url, session, 2)).closed(), 4004);
        const back = await host(on.url, session, 3);
        await back.next();
        assert.equal(String(read(await back.next()).body), "survives");
        await on.stop();
      } finally {
        rmSync(dir, { recursive: true, force: true });
      }
    });
  });
});
