// The whole road (relay/LINE.md): a hub that dials out, a client that pairs by the link, a call answered and a stream followed; then
// everything that must be refused. Raw clients speak the line with the module's own handshake and break its rules.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createServer } from "node:http";
import { readdirSync, readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";
import { after, before, test } from "node:test";
import { ask, frame, framesOf, Line, prologue, proof, readLink } from "../line.js";
import { newKey, strangeRelay, token, until, world } from "./world.js";

let on;
let link;
let person;
const lines = [];
before(
  async () => {
    on = await world();
    person = (method, params) => on.hub.person(method, params);
    await on.turnOn();
  },
  { timeout: 60_000 },
);
after(async () => {
  for (const line of lines) line.close(); // Of a test that failed on its way.
  await on?.stop();
});

const text = new TextEncoder();
const words = new TextDecoder();
const offered = async () => readLink((link = (await person("phone.pair")).offer.link));
const jwt = (dev, more = {}) =>
  token({ sub: "someone", dev, role: "client", sid: link.split(".")[3], ...more });
let devices = 0;

/** A client as a page makes one. `dev` is its device at the relay. */
async function client(more = {}) {
  const { session, hub, digits, secret } = await offered();
  const dev = `phone-${++devices}`;
  const states = [];
  const key = await newKey();
  const line = new Line({
    relay: on.relayUrl,
    session,
    hub,
    key,
    token: async () => jwt(dev),
    pair: { digits, secret, name: `Phone ${devices}` },
    changed: (state, why) => states.push(`${state} ${why}`.trim()),
    ...more,
  });
  lines.push(line);
  return { line, key, dev, states, hub, session };
}
const isUp = (line) => until("line up", () => line.state === "up");

/** One that is no page: it sends what a test wants, and answers what comes. */
async function raw({
  key,
  session,
  hub,
  dev,
  payload,
  jwt: its = jwt(dev),
  at = prologue(session, dev),
}) {
  const socket = new WebSocket(`${on.relayUrl}/v1/session/${session}`, [
    "intra.relay.v1",
    `intra.token.${its}`,
  ]);
  socket.binaryType = "arraybuffer";
  const inbox = [];
  let code = null;
  socket.onmessage = ({ data }) =>
    inbox.push(typeof data === "string" ? JSON.parse(data) : new Uint8Array(data));
  socket.onclose = (event) => (code = event.code);
  await until("welcome", () => inbox.length || code !== null);
  const send = (body) => socket.send(Buffer.concat([Buffer.from([0, 0, 0, 1]), body]));
  const next = async (ms = 2_000) => {
    await until("message", () => inbox.length, ms).catch(() => {});
    return inbox.shift() ?? null;
  };
  await next();
  const asking = await ask(at, key, hub, payload);
  send(asking.message);
  const answer = await next();
  const met = answer && (await asking.answered(answer));
  const say = async (...frames) => send(await met.out.seal(Buffer.concat(frames)));
  const hear = async (ms) => {
    const body = await next(ms);
    return body && [...framesOf(await met.back.open(body))];
  };
  return {
    ...met,
    socket,
    send,
    next,
    say,
    hear,
    first: asking.message,
    closed: () => code,
    end: () => socket.close(),
  };
}

const call = (number, method, params = {}) =>
  frame(2, number, text.encode(JSON.stringify({ jsonrpc: "2.0", id: 1, method, params })));
const answerIn = (frames) => JSON.parse(words.decode(frames.find((it) => it.kind === 2).bytes));

test("a phone pairs by the link, calls, and follows a stream", async () => {
  const { line, states } = await client();
  await isUp(line);
  assert.deepEqual(states, ["up"]);
  const { devices: paired, line: told } = await person("phone.get");
  assert.equal(paired.at(-1).name, `Phone ${devices}`);
  assert.equal(told.account, "ada@example.test");

  const { thread } = await person("threads.start", {
    provider: "mock",
    cwd: on.dir,
    text: "a made-up chat",
  });
  const { threads } = await line.call("threads.list");
  assert.deepEqual(
    threads.map((it) => it.id),
    [thread.id],
  );
  const read = await line.call("threads.read", { thread: thread.id });
  assert.match(JSON.stringify(read), /a made-up chat/);

  const stop = new AbortController();
  const seen = [];
  const following = (async () => {
    for await (const { event, data } of line.follow(
      "threads.list",
      { watch: true },
      { signal: stop.signal },
    )) {
      seen.push(event);
      if (event === "snapshot") assert.equal(data.threads[0].id, thread.id);
    }
  })();
  await until("snapshot", () => seen.length);
  await line.call("threads.send", { threadId: thread.id, text: "and more" });
  await until("change", () => seen.includes("thread.updated"));
  stop.abort();
  await following;
  assert.match(JSON.stringify(await line.call("threads.read", { thread: thread.id })), /and more/);
  line.close();
});

test("it may call what a paired phone may, and no route more", async () => {
  const { line } = await client();
  await isUp(line);
  const refused = [];
  for (const method of [
    "phone.get",
    "phone.pair",
    "phone.line",
    "phone.unpair",
    "threads.start",
    "providers.list",
    "shell.get",
    "state.get",
    "git.status",
    "mcpservers.list",
    "data.get",
    "no.such",
  ]) {
    await assert.rejects(
      line.call(method),
      (error) => (refused.push([method, error.code]), error.name === "CallError"),
    );
  }
  assert.ok(
    refused.every(
      ([method, code]) => code === (method === "no.such" ? -32601 : -32003) || code === -32601,
    ),
    JSON.stringify(refused),
  );
  assert.equal(refused.find(([method]) => method === "phone.pair")[1], -32003);
  line.close();
});

test("a phone comes again with its key alone, and is out at once when it is unpaired", async () => {
  const { line, key, dev, hub, session } = await client();
  await isUp(line);
  line.close();
  const states = [];
  const again = new Line({
    relay: on.relayUrl,
    session,
    hub,
    key,
    token: async () => jwt(dev),
    changed: (state, why) => states.push([state, why]),
  });
  const events = [];
  const following = (async () => {
    for await (const it of again.follow("threads.list", { watch: true })) events.push(it);
  })();
  following.catch(() => {});
  await until("snapshot", () => events.length);
  const id = (await person("phone.get")).devices.at(-1).id;
  const began = Date.now();
  await person("phone.unpair", { id });
  await assert.rejects(following, { name: "LineError", unknown: true });
  assert.ok(Date.now() - began < 1_000);
  assert.deepEqual(states.at(-1), ["ended", "this device was removed at the hub"]);
  await assert.rejects(again.call("threads.list"), { name: "LineError", unknown: false });
  // Its key opens nothing any more.
  const third = new Line({ relay: on.relayUrl, session, hub, key, token: async () => jwt(dev) });
  await until("refusal", () => third.state === "unpaired");
});

test("the hub's file has the phone's public key and no secret, and only its owner reads what is one", async () => {
  const kept = JSON.parse(readFileSync(join(on.root, "remote/devices.json"), "utf8"));
  assert.ok(kept.devices.every((it) => /^[\w-]{43}$/.test(it.key) && it.digest === ""));
  const { statSync } = await import("node:fs");
  for (const name of ["line-key", "line-credential", "line.json", "devices.json"])
    assert.equal(statSync(join(on.root, "remote", name)).mode & 0o777, 0o600);
  const credential = readFileSync(join(on.root, "remote/line-credential"), "utf8");
  const secret = link.split(".")[6];
  assert.match(credential, /^intra_dev_/);
  assert.ok(!on.hub.log.join("\n").includes(credential) && !on.hub.log.join("\n").includes(secret));
});

test("another hub's key gets no answer", async () => {
  const { session } = await offered();
  const wrong = await raw({
    key: await newKey(),
    session,
    hub: (await newKey()).publicKey,
    dev: "stray-1",
  });
  assert.equal(wrong.said, undefined);
  assert.equal(await wrong.next(300), null);
  wrong.end();
});

test("a session or a device that isn't the one named gets none either, nor a first message that carries something", async () => {
  const { session, hub } = await offered();
  const key = await newKey();
  for (const more of [
    { at: prologue(session, "someone-else") },
    { at: prologue("another", "stray-2") },
    { payload: Uint8Array.of(1) },
  ]) {
    const it = await raw({ key, session, hub, dev: "stray-2", ...more });
    assert.equal(it.said, undefined);
    it.end();
  }
});

test("a key the hub doesn't know is told so and nothing else, and pairs with neither a wrong proof nor another handshake's", async () => {
  const { session, hub, digits, secret } = await offered();
  const key = await newKey();
  const stranger = await raw({ key, session, hub, dev: "stray-3" });
  assert.deepEqual([...stranger.said], [1]);
  await stranger.say(call(1, "threads.list"));
  assert.equal(await stranger.hear(300), null);
  stranger.end();

  const name = text.encode("Eve");
  const one = await raw({ key, session, hub, dev: "stray-3" });
  const old = await proof(secret, digits, one.hash);
  one.end();
  for (const bytes of [
    old,
    await proof(
      secret.map((b) => b ^ 1),
      digits,
      one.hash,
    ),
  ]) {
    const it = await raw({ key, session, hub, dev: "stray-3" });
    await it.say(frame(5, 0, Buffer.concat([bytes, name])));
    const [said] = await it.hear();
    assert.deepEqual(
      [said.kind, words.decode(said.bytes)],
      [7, "that is not the pairing code the app showed"],
    );
    it.end();
  }
  // The digits alone are not enough, however often they come, and cost the person's own phone nothing.
  for (let i = 0; i < 6; i++) {
    const it = await raw({ key, session, hub, dev: "stray-3" });
    await it.say(
      frame(5, 0, Buffer.concat([await proof(new Uint8Array(16), digits, it.hash), name])),
    );
    assert.equal((await it.hear())[0].kind, 7);
    it.end();
  }
  assert.ok(!(await person("phone.get")).devices.some((it) => it.name === "Eve"));
  const right = await raw({ key, session, hub, dev: "stray-3" });
  await right.say(
    frame(5, 0, Buffer.concat([await proof(secret, digits, right.hash), text.encode("Ada's")])),
  );
  assert.equal((await right.hear())[0].kind, 6);
  right.end();
  const { id } = (await person("phone.get")).devices.find((it) => it.name === "Ada's");
  await person("phone.unpair", { id });
});

/** A paired key, for raw lines. */
async function paired() {
  const it = await client();
  await isUp(it.line);
  it.line.close();
  return { key: it.key, session: it.session, hub: it.hub, dev: it.dev };
}

test("a changed, replayed, swapped or lost message ends the line, and a new handshake opens one", async () => {
  const who = await paired();
  const { out: _, ...rest } = who;
  const works = async (it, number = 1) => {
    await it.say(call(number, "threads.list"));
    return answerIn(await it.hear());
  };
  const cases = {
    changed: async (it) => {
      const body = await it.out.seal(call(2, "threads.list"));
      body[body.length >> 1] ^= 1;
      it.send(body);
    },
    replayed: async (it) => {
      const body = await it.out.seal(call(2, "threads.list"));
      it.send(body);
      assert.ok(answerIn(await it.hear()).result);
      it.send(body);
    },
    swapped: async (it) => {
      const [two, three] = [
        await it.out.seal(call(2, "threads.list")),
        await it.out.seal(call(3, "threads.list")),
      ];
      it.send(three);
      it.send(two);
    },
    lost: async (it) => {
      await it.out.seal(call(2, "threads.list"));
      it.send(await it.out.seal(call(3, "threads.list")));
    },
  };
  for (const [name, break_] of Object.entries(cases)) {
    const it = await raw(rest);
    assert.deepEqual([...it.said], [0], name);
    assert.ok((await works(it)).result, name);
    await break_(it);
    assert.equal(await it.hear(300), null, name);
    // The line is gone for good: the right next message doesn't open either.
    await it.say(call(9, "threads.list"));
    assert.equal(await it.hear(300), null, name);
    it.end();
  }
});

test("an old first message, sent again, is answered and gets nothing done", async () => {
  const who = await paired();
  const it = await raw(who);
  await it.say(call(1, "threads.list"));
  assert.ok(answerIn(await it.hear()).result);
  it.send(it.first);
  assert.equal((await it.next()).length, 49);
  // What the line before still had to say is no first word of this one.
  await it.say(call(2, "threads.list"));
  assert.equal(await it.next(300), null);
  it.end();
});

test("a frame that makes no sense ends the line", async () => {
  const who = await paired();
  for (const bad of [
    [frame(9, 1)],
    [frame(2, 1, text.encode("{}")).slice(0, -1)],
    [call(5, "threads.list"), call(5, "threads.list")],
    [call(5, "threads.list"), call(4, "threads.list")],
    [frame(4, 0, Uint8Array.of(1))],
    [frame(5, 0, new Uint8Array(40))],
    Array.from({ length: 65 }, (_, i) => frame(1, i + 1, Uint8Array.of(32))),
  ]) {
    const it = await raw(who);
    await it.say(...bad);
    await it.hear(200);
    await it.say(call(90, "threads.list"));
    assert.equal(await it.hear(200), null);
    it.end();
  }
});

test("a slow reader stops its own stream, and a big message comes whole", async () => {
  const { line } = await client();
  await isUp(line);
  const { thread } = await person("threads.start", { provider: "mock", cwd: on.dir, text: "x" });
  // Out: ten parts of one message, which the hub reads whole before its route finds it too long.
  await assert.rejects(
    line.call("threads.send", { threadId: thread.id, text: "a".repeat(640_000) }),
    /it has 640,000/,
  );
  // Back: over the credit of a call, and of all of them together over the line's.
  const long = "0123456789abcdef".repeat(7_000);
  for (let i = 0; i < 4; i++)
    await person("threads.send", { threadId: thread.id, text: `${i}${long}` });
  const slow = line.follow("threads.list", { watch: true });
  await slow.next();
  const read = async () => JSON.stringify(await line.call("threads.read", { thread: thread.id }));
  const whole = (it) => [0, 1, 2, 3].every((i) => it.includes(`${i}${long}`));
  await until("the long messages", async () => whole(await read()));
  // Several at once are each other's neighbours on the line: none waits for the slow one.
  const all = await Promise.all([read(), read(), read(), line.call("threads.list")]);
  assert.ok(all.slice(0, 3).every(whole));
  await slow.return();
  assert.equal(line.state, "up");
  line.close();
});

test("without credit a call waits, and the others go on", async () => {
  const who = await paired();
  const { thread } = await person("threads.start", {
    provider: "mock",
    cwd: on.dir,
    text: "y".repeat(110_000),
  });
  for (let i = 0; i < 3; i++)
    await person("threads.send", { threadId: thread.id, text: "y".repeat(110_000) });
  const it = await raw(who);
  await it.say(call(1, "threads.read", { thread: thread.id }));
  let got = 0;
  let kinds = [];
  for (let frames; (frames = await it.hear(700));)
    for (const one of frames) ((got += one.bytes.length), kinds.push(one.kind));
  assert.equal(got, 256 * 1024);
  assert.ok(kinds.every((kind) => kind === 1));
  await it.say(call(2, "threads.list"));
  const other = [];
  for (let frames; (frames = await it.hear(700));) other.push(...frames);
  assert.ok(other.length && other.every((one) => one.call === 2) && other.at(-1).kind === 3);
  it.end();
});

test("the relay's break is crossed, and a call without its answer is told as unknown and not sent again", async () => {
  const { line, states } = await client();
  await isUp(line);
  const { thread } = await person("threads.start", { provider: "mock", cwd: on.dir, text: "z" });
  // The hub's process is held, so the call has left and no answer can come.
  process.kill(on.hub.pid, "SIGSTOP");
  const asked = line.call("threads.send", { threadId: thread.id, text: "only-once" });
  asked.catch(() => {});
  await new Promise((done) => setTimeout(done, 300));
  on.cut();
  await assert.rejects(asked, { name: "LineError", unknown: true });
  process.kill(on.hub.pid, "SIGCONT");
  await until("line again", () => line.state === "up");
  assert.ok(states.some((it) => it.startsWith("away")));
  assert.equal((await line.call("threads.list")).threads.length > 0, true);
  const read = JSON.stringify(await line.call("threads.read", { thread: thread.id }));
  assert.ok(read.split("only-once").length <= 2);
  line.close();
});

test("the hub comes back by itself after a restart, with the same key and phones", async () => {
  const { line } = await client();
  await isUp(line);
  await on.restart();
  await on.up();
  await until("line again", () => line.state === "up", 40_000);
  assert.ok(await line.call("threads.list"));
  line.close();
});

test("the client's own side ends a line that something was done to", async () => {
  const Real = globalThis.WebSocket;
  const who = await paired();
  for (const [name, bend] of Object.entries({
    changed: (body, tell) => ((body[20] ^= 1), tell(body)),
    twice: (body, tell) => (tell(body.slice()), tell(body)),
    lost: () => {},
  })) {
    let bodies = 0;
    let bent = 0;
    globalThis.WebSocket = class extends Real {
      set onmessage(hear) {
        super.onmessage = (event) => {
          const body = typeof event.data === "string" ? null : new Uint8Array(event.data);
          // The second message of the handshake goes through; the third body is bent, once.
          if (body && ++bodies === 3 && !bent++)
            return bend(body, (it) => hear({ data: it.buffer }));
          hear(event);
        };
      }
    };
    const line = new Line({ ...who, relay: on.relayUrl, token: async () => jwt(who.dev) });
    await isUp(line);
    const handshakes = [];
    line.changed = (state) => handshakes.push(state);
    await line.call("threads.list");
    const second = line.call("threads.list").catch((error) => error);
    const third = line.call("threads.list").catch((error) => error);
    const results = await Promise.all([second, third]);
    globalThis.WebSocket = Real;
    if (name !== "twice")
      assert.ok(
        results.some((it) => it.name === "LineError" && it.unknown),
        `${name} ${JSON.stringify(results)}`,
      );
    await until(
      `a new line after ${name}`,
      () => line.state === "up" && handshakes.includes("connecting"),
    );
    assert.ok((await line.call("threads.list")).threads);
    line.close();
  }
});

test("a token that is over opens nothing, and the hub renews its own before it is", async () => {
  const { session, hub } = await offered();
  const now = Math.floor(Date.now() / 1000);
  await assert.rejects(
    raw({
      key: await newKey(),
      session,
      hub,
      dev: "stray-4",
      jwt: jwt("stray-4", { iat: now - 900, exp: now - 1 }),
    }).then((it) => assert.notEqual(it.closed(), null) || Promise.reject(new Error("refused"))),
  );
  // The service says that the next ones end in a little over two minutes, so the hub is there again within seconds.
  on.front.bend = (path, json) =>
    /(renew|lease)$/.test(path) ? { ...json, exp: Math.floor(Date.now() / 1000) + 122 } : json;
  on.cut();
  await until("breaks", async () => (await person("phone.get")).line.state !== "on");
  await on.up();
  const before = on.front.asked.filter((it) => it.endsWith("/renew")).length;
  await until(
    "renewals",
    () => on.front.asked.filter((it) => it.endsWith("/renew")).length >= before + 2,
  );
  assert.equal((await person("phone.get")).line.state, "on");
  assert.equal(on.front.asked.filter((it) => it.endsWith("/lease")).length, 2); // Once for each start of the hub.
  on.front.bend = (_path, json) => json;
});

test("a relay whose certificate isn't trusted, or is for another name, is told nothing", async () => {
  for (const relay of on.wrongRelayUrls) {
    await person("phone.line", { on: true, relay });
    const { state } = await until("a refusal", async () => {
      const now = (await person("phone.get")).line;
      return /certificate is not one this computer trusts for that name/.test(now.why) && now;
    });
    assert.equal(state, "connecting");
    await assert.rejects(person("phone.pair"), /turn phone access on/);
  }
  await person("phone.line", { on: true, relay: on.secureRelayUrl });
  await on.up();
});

const pause = (ms) => new Promise((done) => setTimeout(done, ms));

test("a relay that resets its connections ends no hub", async () => {
  let met = 0;
  const strange = await strangeRelay(
    on.made,
    (_, raw) => (met++, setTimeout(() => raw.resetAndDestroy(), 100)),
  );
  try {
    await person("phone.line", { on: true, relay: strange.url });
    await until("third connection", () => met >= 3);
    await pause(300);
    assert.ok(await person("phone.get"));
  } finally {
    strange.stop();
  }
  await person("phone.line", { on: true, relay: on.secureRelayUrl });
  await on.up();
});

test("a relay that asks without end and reads nothing fills no memory, and is let go of at once", async () => {
  const held = () => Number(execFileSync("ps", ["-o", "rss=", "-p", on.hub.pid])) / 1024;
  const pings = Buffer.concat(
    Array(5_000).fill(Buffer.concat([Buffer.from([0x89, 125]), Buffer.alloc(125)])),
  );
  const strange = await strangeRelay(on.made, (socket) => {
    socket.pause();
    const more = () => {
      while (!socket.destroyed && socket.write(pings));
      if (!socket.destroyed) socket.once("drain", more);
    };
    more();
  });
  try {
    const before = held();
    await person("phone.line", { on: true, relay: strange.url });
    await pause(3_000);
    assert.ok(held() - before < 64, `${Math.round(held() - before)} MB more`);
    await person("phone.line", { on: true, relay: on.secureRelayUrl });
    await until("line", async () => (await person("phone.get")).line.state === "on", 5_000);
  } finally {
    strange.stop();
  }
});

test("a time out of all reason from the accounts service ends no hub", async () => {
  const write = JSON.stringify;
  for (const exp of ["9000000000000000000", "-9223372036854775808"]) {
    const asked = on.front.asked.length;
    on.front.bend = (path, json) => (/(renew|lease)$/.test(path) ? { ...json, exp: "EXP" } : json);
    // No number of JavaScript's is as large.
    JSON.stringify = (...all) => write(...all)?.replace('"EXP"', exp);
    try {
      on.cut();
      await until("lease", () =>
        on.front.asked.slice(asked).some((it) => /(renew|lease)$/.test(it)),
      );
      await pause(500);
      assert.ok(await person("phone.get"));
    } finally {
      JSON.stringify = write;
      on.front.bend = (_path, json) => json;
    }
  }
  on.cut();
  await until("break", async () => (await person("phone.get")).line.state !== "on");
  await on.up();
});

// A Mac can't take descriptors from a program that runs.
const noLimits = process.platform === "darwin" && "prlimit is Linux's";
test(
  "a call closed in the very message that asked it ends no hub, even with no descriptor left",
  { skip: noLimits },
  async () => {
    const it = await raw(await paired());
    await it.say(frame(4, 0, new Uint8Array(4)));
    await pause(200);
    const limit = (to) => execFileSync("prlimit", ["--pid", on.hub.pid, `--nofile=${to}:`]);
    limit(3);
    try {
      await it.say(call(1, "threads.list"), frame(3, 1));
      await pause(300);
    } finally {
      limit(1024);
    }
    assert.ok(readdirSync(`/proc/${on.hub.pid}/fd`).length);
    await it.say(call(2, "threads.list"));
    assert.ok(answerIn(await it.hear()).result);
    it.end();
  },
);

test("a stranger's handshakes don't keep a paired phone out", async () => {
  const who = await paired();
  const stranger = new WebSocket(`${on.relayUrl}/v1/session/${who.session}`, [
    "intra.relay.v1",
    `intra.token.${jwt("stray-5")}`,
  ]);
  await new Promise((done) => (stranger.onopen = done));
  const { message } = await ask(prologue(who.session, "stray-5"), await newKey(), who.hub);
  const send = () => stranger.send(Buffer.concat([Buffer.alloc(4), message]));
  for (let i = 0; i < 150; i++) send();
  const sending = setInterval(send, 12);
  try {
    await pause(500);
    for (let i = 0; i < 5; i++) {
      const it = await raw(who).catch(() => null);
      assert.deepEqual([...(it?.said ?? [])], [0], `handshake ${i + 1}`);
      it.end();
      await pause(100);
    }
    assert.equal(stranger.readyState, 1);
  } finally {
    clearInterval(sending);
    stranger.close();
  }
});

test("in headless Chromium: it pairs, calls and follows, keeps its key over a reload, and can't give it away", async () => {
  const { chromium } = createRequire(import.meta.url)("playwright");
  const module = readFileSync(new URL("../line.js", import.meta.url));
  const page_ = createServer((request, response) => {
    const js = request.url === "/line.js";
    response.writeHead(200, { "content-type": js ? "text/javascript" : "text/html" });
    response.end(js ? module : "<!doctype html><title>line</title>");
  });
  await new Promise((done) => page_.listen(0, "localhost", done));
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage();
    await page.goto(`http://localhost:${page_.address().port}/`);
    await offered();
    const its = { relay: on.relayUrl, link, jwt: jwt("chromium") };
    const first = await page.evaluate(async ({ relay, link, jwt }) => {
      const { Line, ownKey, readLink } = await import("/line.js");
      const { session, hub, digits, secret } = readLink(link);
      const key = await ownKey();
      const line = new Line({
        relay,
        session,
        hub,
        key,
        token: async () => jwt,
        pair: { digits, secret, name: "Chromium" },
      });
      const { threads } = await line.call("threads.list");
      let event;
      for await (const it of line.follow("threads.list", { watch: true })) {
        event = it.event;
        break;
      }
      const exported = await crypto.subtle.exportKey("pkcs8", key.privateKey).then(
        () => "it did",
        (error) => error.name,
      );
      line.close();
      return { threads: threads.length, event, exported, key: [...key.publicKey] };
    }, its);
    assert.ok(first.threads > 0);
    assert.deepEqual([first.event, first.exported], ["snapshot", "InvalidAccessError"]);
    await page.reload();
    const second = await page.evaluate(async ({ relay, link, jwt }) => {
      const { Line, ownKey, readLink } = await import("/line.js");
      const { session, hub } = readLink(link);
      const key = await ownKey();
      const line = new Line({ relay, session, hub, key, token: async () => jwt });
      const { threads } = await line.call("threads.list");
      line.close();
      return { threads: threads.length, key: [...key.publicKey] };
    }, its);
    assert.deepEqual(second, { threads: first.threads, key: first.key });
    assert.ok((await person("phone.get")).devices.some((it) => it.name === "Chromium"));
  } finally {
    await browser.close();
    page_.close();
  }
});

test("a hub that isn't this one can't answer, and the hub it put out stays out until the person says so", async () => {
  const { line, states } = await client();
  await isUp(line);
  // Another device of the same account takes the session, as the accounts service could.
  const other = await on.device("Another hub");
  const lease = (await other.call(`/v1/sessions/${line.session}/lease`, { method: "POST" })).json;
  const socket = new WebSocket(`${on.relayUrl}/v1/session/${line.session}`, [
    "intra.relay.v1",
    `intra.token.${lease.token}`,
  ]);
  socket.binaryType = "arraybuffer";
  const heard = [];
  socket.onmessage = ({ data }) => {
    if (typeof data === "string") return;
    const frame_ = new Uint8Array(data);
    heard.push(frame_.length - 1 - frame_[0]);
    // It answers with something of the right length.
    const back = new Uint8Array(1 + frame_[0] + 49);
    back.set(frame_.slice(0, 1 + frame_[0]));
    crypto.getRandomValues(back.subarray(1 + frame_[0]));
    socket.send(back);
  };
  const { why } = await until("stop", async () => {
    const now = (await person("phone.get")).line;
    return now.state === "stopped" && now;
  });
  assert.equal(why, "another hub took this one's place");
  await until("a first message", () => heard.length);
  await new Promise((done) => setTimeout(done, 300));
  // It got a first message, which holds nothing, and not a word more.
  assert.deepEqual([...new Set(heard)], [96]);
  assert.notEqual(line.state, "up");
  assert.equal(states.filter((it) => it === "up").length, 1);
  await person("phone.line", { on: true });
  await on.up();
  await until("line again", () => line.state === "up", 40_000);
  socket.close();
  line.close();
});

test("off is off at once, for every phone", async () => {
  const { line } = await client();
  await isUp(line);
  await person("phone.line", { on: false });
  await until("away", () => line.state === "away");
  const now = await person("phone.get");
  assert.equal(now.line.state, "off");
  assert.equal(now.offer?.link, undefined);
  await assert.rejects(person("phone.pair"), /turn phone access on/);
  line.close();
});
