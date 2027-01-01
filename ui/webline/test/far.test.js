// The line between two computers (relay/LINE.md): the real hubs, relay and accounts service; an agent of a chat on one sets up and
// runs chats on the other by the tools it has, through its own way in (POST /mcp). Then everything that must be refused.
import assert from "node:assert/strict";
import { generateKeyPairSync } from "node:crypto";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { after, before, test } from "node:test";
import { ask, frame, framesOf, prologue } from "../line.js";
import { until, world } from "./world.js";

let on;
let mac;
let windows;
let far;
before(
  async () => {
    on = await world();
    await on.turnOn();
    mac = on.hub;
    windows = await on.second("Windows PC");
    far = await until("the other computer", async () => {
      const all = await mac.person("computers.list");
      return all.computers.find((it) => !it.here && it.on);
    });
  },
  { timeout: 90_000 },
);
after(async () => {
  await windows?.stop();
  await on?.stop();
});

/** An agent in a chat on the Mac with this permission, as its CLI calls its tools. */
async function agent(permission = "full") {
  const { thread } = await mac.person("threads.start", {
    provider: "mock",
    cwd: on.dir,
    permission,
  });
  return { thread: thread.id, call: await toolsOf(mac, thread.id) };
}

/** The tools as the agent of this chat calls them, on the computer the chat is on. */
async function toolsOf(hub, thread) {
  const { token: its } = await hub.control({ op: "issue", thread });
  return async (name, args = {}) => {
    const answer = await fetch(`${hub.ready.url}/mcp`, {
      method: "POST",
      headers: { authorization: `Bearer ${its}` },
      body: JSON.stringify({
        jsonrpc: "2.0",
        id: 1,
        method: "tools/call",
        params: { name, arguments: args },
      }),
    });
    const { result, error } = await answer.json();
    if (error) throw new Error(error.message);
    if (result.isError) throw new Error(result.content[0].text);
    return result.structuredContent ?? JSON.parse(result.content[0].text);
  };
}

const threadsThere = async () => (await windows.person("threads.list")).threads;

test("an agent sees the other computer, and starts, sends, reads, waits, answers and stops a chat there", async () => {
  const { thread, call } = await agent();
  const { computers } = await call("computers_list");
  assert.deepEqual(
    computers.map((it) => [it.name, it.on, it.here]),
    [
      ["Mac", true, true],
      ["Windows PC", true, false],
    ],
  );
  const computer = "Windows PC";
  const { providers } = await call("providers_list", { computer });
  assert.ok(providers.some((it) => it.id === "mock"));
  const cwd = join(windows.root, "..", "made-there");
  await call("projects_create", {
    computer,
    commandId: "c-1",
    projectId: "p-1",
    title: "Made there",
    workspaceRoot: cwd,
    createWorkspaceRootIfMissing: true,
  });
  assert.ok(existsSync(cwd));
  const { projects } = await call("projects_list", { computer });
  assert.ok(projects.some((it) => it.id === "p-1"));
  assert.ok(!(await call("projects_list")).projects.some((it) => it.id === "p-1"));

  const started = await call("threads_start", {
    computer,
    provider: "mock",
    cwd,
    text: "/question",
    idempotencyKey: "fix-login",
  });
  const id = started.thread.id;
  // Its own permission, not the least there is; and a chat of that computer alone.
  assert.equal(started.thread.permission, "full");
  assert.notEqual(id, "fix-login");
  assert.ok((await threadsThere()).some((it) => it.id === id));
  assert.ok(!(await mac.person("threads.list")).threads.some((it) => it.id === id));
  // The same key finds the same chat.
  const again = await call("threads_start", {
    computer: far.id,
    provider: "mock",
    cwd,
    text: "/question",
    idempotencyKey: "fix-login",
  });
  assert.equal(again.thread.id, id);

  const asked = await until("its question", async () => {
    const now = await call("threads_wait", { computer, threadId: id, timeoutMs: 2_000 });
    return now.pendingQuestionRequestIds.length ? now : null;
  });
  const [requestId] = asked.pendingQuestionRequestIds;
  const answered = await call("threads_answer", {
    computer,
    threadId: id,
    requestId,
    answers: { q1: ["Red"] },
  });
  assert.equal(answered.answered, true);
  await call("threads_wait", { computer, threadId: id });
  const send = () =>
    call("threads_send", {
      computer,
      threadId: id,
      text: "and more, from the Mac",
      idempotencyKey: "more-once",
    });
  const sent = await send();
  await call("threads_wait", { computer, threadId: id });
  const read = async () => JSON.stringify(await call("threads_read", { computer, thread: id }));
  const before = await read();
  assert.match(before, /and more, from the Mac/);
  assert.match(before, /Red/);
  // Sent again with its key, it is not said again.
  assert.equal((await send()).runId, sent.runId);
  await call("threads_wait", { computer, threadId: id });
  const times = (all) => all.split("and more, from the Mac").length;
  assert.equal(times(await read()), times(before));
  await call("threads_rename", { computer, threadId: id, title: "Named from the Mac" });
  assert.ok(
    (await call("threads_list", { computer })).threads.some(
      (it) => it.title === "Named from the Mac",
    ),
  );
  await call("threads_send", { computer, threadId: id, text: "/question" });
  assert.equal((await call("threads_stop", { computer, threadId: id })).stopped, true);
  await call("threads_archive", { computer, threadId: id, archived: true });
  assert.ok(!(await threadsThere()).some((it) => it.id === id && !it.archived));
  assert.ok(thread);
});

test("two chats that say the same key get two results there, and each its own again", async () => {
  const [one, two] = [await agent(), await agent()];
  const start = ({ call }) =>
    call("threads_start", {
      computer: far.id,
      provider: "mock",
      cwd: on.dir,
      idempotencyKey: "fix the login: v1.2",
    });
  const id = (await start(one)).thread.id;
  assert.notEqual((await start(two)).thread.id, id);
  assert.equal((await start(one)).thread.id, id);
  const send = ({ call }) =>
    call("threads_send", {
      computer: far.id,
      threadId: id,
      text: "one more",
      idempotencyKey: "more.once",
    });
  const { runId } = await send(one);
  assert.notEqual((await send(two)).runId, runId);
  assert.equal((await send(one)).runId, runId);
});

test("an answer larger than a call's credit comes whole from the other computer", async () => {
  const { call } = await agent();
  const { thread } = await call("threads_start", {
    computer: far.id,
    provider: "mock",
    cwd: on.dir,
  });
  // A message holds 120,000 characters at most; three bytes each make it 300 KB.
  const long = `${"€".repeat(100_000)} the last of it`;
  await call("threads_send", { computer: far.id, threadId: thread.id, text: long });
  await call("threads_wait", { computer: far.id, threadId: thread.id });
  // A page stops at about 50 kB, but holds one item whole whatever its size.
  let before;
  let mine;
  do {
    const page = await call("threads_read", { computer: far.id, thread: thread.id, before });
    mine ??= page.items.find((it) => it.data.type === "user_message");
    before = page.next;
  } while (!mine && before);
  assert.equal(mine?.data.text, long);
});

test("the line cut in the middle of a start, asked again with the same key: one chat", async () => {
  const { call } = await agent();
  const start = () =>
    call("threads_start", {
      computer: far.id,
      provider: "mock",
      cwd: on.dir,
      title: "Cut in two",
      text: "a made-up job",
      idempotencyKey: "cut-once",
    });
  const first = start().catch((error) => error.message);
  await new Promise((done) => setTimeout(done, 5));
  on.cut();
  await first;
  const answer = await until(
    "an answer once both are back",
    () => start().catch(() => null),
    40_000,
  );
  assert.equal(answer.thread.title, "Cut in two");
  assert.equal((await threadsThere()).filter((it) => it.title === "Cut in two").length, 1);
});

test("an agent gets no more there than its chat has here", async () => {
  const { call } = await agent("ask");
  await assert.rejects(
    call("threads_start", {
      computer: far.id,
      provider: "mock",
      cwd: on.dir,
      permission: "full",
    }),
    /more than this chat may do/,
  );
  const { thread } = await call("threads_start", {
    computer: far.id,
    provider: "mock",
    cwd: on.dir,
  });
  assert.equal(thread.permission, "ask");
});

test("below Full access an agent changes only the chats started from its computer, and reads any", async () => {
  const { thread } = await windows.person("threads.start", {
    provider: "mock",
    cwd: on.dir,
    permission: "ask",
  });
  const theirs = { computer: far.id, threadId: thread.id };
  const less = await agent("ask");
  for (const [name, more] of [
    ["threads_send", { text: "from there" }],
    ["threads_steer", { text: "from there" }],
    ["threads_stop", {}],
    ["threads_rename", { title: "Not mine" }],
    ["threads_archive", { archived: true }],
  ])
    await assert.rejects(
      less.call(name, { ...theirs, ...more }),
      /not started from the computer/,
      name,
    );
  await less.call("threads_read", { computer: far.id, thread: thread.id });
  await (await agent("full")).call("threads_rename", { ...theirs, title: "By full access" });
  // One started from this computer, by another chat of it.
  const made = await (
    await agent("ask")
  ).call("threads_start", {
    computer: far.id,
    provider: "mock",
    cwd: on.dir,
  });
  const ours = { computer: far.id, threadId: made.thread.id };
  await less.call("threads_send", { ...ours, text: "one more" });
  await less.call("threads_steer", { ...ours, text: "and this" });
  await less.call("threads_stop", ours);
  await less.call("threads_rename", { ...ours, title: "Ours" });
  await less.call("threads_archive", { ...ours, archived: true });
});

test("below Full access or planning, an agent adds no project on the other computer", async () => {
  const repo = join(windows.root, "..", "a-repository");
  mkdirSync(join(repo, "inside"), { recursive: true });
  const git = (...args) =>
    execFileSync("git", ["-C", repo, "-c", "user.name=t", "-c", "user.email=t@t.test", ...args]);
  git("init", "-q", "-b", "main");
  git("commit", "-q", "--allow-empty", "-m", "first");
  const plain = join(windows.root, "..", "not-a-project");
  mkdirSync(plain);
  const roots = async () =>
    (await windows.person("projects.list")).projects.map((it) => it.workspaceRoot).sort();
  const before = await roots();
  const create = (call, id, workspaceRoot) =>
    call("projects_create", {
      computer: far.id,
      commandId: `c-${id}`,
      projectId: `p-${id}`,
      title: id,
      workspaceRoot,
      createWorkspaceRootIfMissing: true,
    });
  const start = (call, more) =>
    call("threads_start", { computer: far.id, provider: "mock", ...more });
  const never = join(windows.root, "..", "never-made");
  for (const permission of ["ask", "plan"]) {
    const { call } = await agent(permission);
    await assert.rejects(create(call, permission, never), /needs Full access/, permission);
    await assert.rejects(start(call, { cwd: plain }), /needs Full access/, permission);
    await assert.rejects(
      start(call, { cwd: repo, worktree: { branch: `no-${permission}` } }),
      /needs Full access/,
      permission,
    );
  }
  assert.ok(!existsSync(never));
  assert.equal(git("branch", "--list", "no-*").toString(), "");
  assert.deepEqual(await roots(), before);
  await create((await agent("full")).call, "the-repository", repo);
  const { call } = await agent("ask");
  await start(call, { cwd: repo });
  await start(call, { cwd: repo, worktree: { branch: "from-there" } });
  await start(call, {});
  assert.equal((await roots()).length, before.length + 1);
  // A worktree the person opened as a project, of a repository that is none: a start there adds no other one.
  const main = join(windows.root, "..", "its-repository");
  const tree = join(windows.root, "..", "its-worktree");
  mkdirSync(main);
  const inMain = (...args) =>
    execFileSync("git", ["-C", main, "-c", "user.name=t", "-c", "user.email=t@t.test", ...args]);
  inMain("init", "-q", "-b", "main");
  inMain("commit", "-q", "--allow-empty", "-m", "first");
  inMain("worktree", "add", "-q", "-b", "side", tree);
  await windows.person("projects.create", {
    commandId: "c-tree",
    projectId: "p-tree",
    title: "Tree",
    workspaceRoot: tree,
  });
  const opened = await roots();
  await start(call, { cwd: tree });
  assert.deepEqual(await roots(), opened);
});

test("the chats an agent of another computer starts there are held as it is, until the person gives one Full access", async () => {
  const start = (params) =>
    windows.person("threads.start", { provider: "mock", cwd: on.dir, ...params });
  const theirs = (await start({ permission: "ask" })).thread.id;
  await windows.person("tasks.lead", { thread: theirs, on: true });
  const { task } = await windows.person("tasks.add", { title: "The person's own" });
  const { call } = await agent("ask");
  const made = (await call("threads_start", { computer: far.id, provider: "mock", cwd: on.dir }))
    .thread.id;
  const held = await toolsOf(windows, made);
  const fresh = join(windows.root, "..", "a-new-folder");
  mkdirSync(fresh);
  const refused = async (tools, name, args, why) => assert.rejects(tools(name, args), why, name);
  const everything = async (tools) => {
    const other = /not started from the computer/;
    await refused(tools, "threads_rename", { threadId: theirs, title: "Taken" }, other);
    await refused(tools, "threads_send", { threadId: theirs, text: "from a chat there" }, other);
    await refused(tools, "threads_stop", { threadId: theirs }, other);
    await refused(tools, "threads_archive", { threadId: theirs, archived: true }, other);
    await refused(tools, "threads_snooze", { threadId: theirs }, other);
    await refused(tools, "threads_lead", { threadId: theirs, leadId: made }, other);
    const project = {
      commandId: "c-held",
      projectId: "p-held",
      title: "Held",
      workspaceRoot: fresh,
    };
    await refused(tools, "projects_create", project, /needs Full access/);
    await refused(tools, "threads_start", { provider: "mock", cwd: fresh }, /needs Full access/);
    const later = { type: "once", runAt: new Date(Date.now() + 3_600_000).toISOString() };
    await refused(
      tools,
      "schedule_task",
      { prompt: "later", schedule: later },
      /needs Full access/,
    );
    await refused(tools, "threads_list", { computer: "Mac" }, /needs Full access/);
    for (const [name, args] of [
      ["tasks_add", { title: "For the person's lead", lead: theirs }],
      ["tasks_suggest", { title: "One more" }],
      ["tasks_change", { task: task.id, title: "Rewritten" }],
      ["tasks_start", { task: task.id }],
      ["tasks_lead", { on: true, all: true }],
      ["theme_set", { theme: null, mode: "dark" }],
      ["code_thread-groups", { group: "Theirs", threads: [theirs] }],
      ["code_pr-open", { cwd: on.dir, number: 1, provider: "mock" }],
      ["code_pr-comment", { threadId: theirs, body: "from a chat there" }],
      ["code_pr-act", { threadId: theirs, action: "approve" }],
      ["code_pr-link", { threadId: theirs, number: 1, cwd: on.dir }],
      ["code_request-secret", { threadId: theirs, cwd: on.dir, label: "A key" }],
    ])
      await refused(tools, name, args, /needs Full access/);
    await tools("tasks_list");
  };
  await everything(held);
  await held("threads_rename", { threadId: made, title: "Its own" });
  // Its own chat is still its own to ask the person in.
  await held("code_request-secret", { threadId: made, cwd: on.dir, label: "A key" });
  const child = (await held("threads_start", { provider: "mock", cwd: on.dir })).thread.id;
  await held("threads_rename", { threadId: child, title: "What it started" });
  const below = await toolsOf(windows, child);
  await everything(below);
  // A chat of that computer's own is held in nothing.
  const own = await toolsOf(windows, (await start({ permission: "ask" })).thread.id);
  await own("threads_rename", { threadId: theirs, title: "By a chat of this computer" });
  await own("tasks_add", { title: "By a chat of this computer" });
  // The person takes away the chat in between: where it came from is still known.
  await windows.person("threads.delete", { threadId: made });
  await refused(below, "threads_rename", { threadId: theirs, title: "Taken" }, /not started from/);
  await windows.person("threads.send", { threadId: child, text: "go on", permission: "full" });
  await windows.person("threads.wait", { threadId: child });
  await below("threads_rename", { threadId: theirs, title: "With Full access" });
  await below("tasks_add", { title: "With Full access" });
});

test("what happens at a computer itself isn't done from another, and nothing else takes the field", async () => {
  const { call } = await agent();
  for (const [name, args] of [
    ["browser_tabs", {}],
    ["delegate_task", { task: "anything" }],
    ["schedule_task", {}],
    ["threads_lead", { threadId: "t", on: true }],
    ["tasks_list", {}],
  ])
    await assert.rejects(
      call(name, { computer: far.id, ...args }),
      /on the computer itself|no tool/,
      name,
    );
  await assert.rejects(
    call("threads_list", { computer: "another account's" }),
    /no computer of this account/,
  );
});

test("a terminal is told to ask an agent, and nothing starts there", async () => {
  const before = (await threadsThere()).length;
  // The person's token with no press in the window: what any program of theirs can make.
  await mac.control({ op: "press", on: false });
  const answer = await fetch(`${mac.ready.url}/rpc`, {
    method: "POST",
    headers: { authorization: `Bearer ${mac.ready.person}` },
    body: JSON.stringify({
      jsonrpc: "2.0",
      id: 1,
      method: "threads.start",
      params: { provider: "mock", cwd: on.dir },
      host: far.id,
    }),
  });
  assert.match((await answer.json()).error.message, /terminal can't call another computer/);
  await mac.control({ op: "press", on: true });
  assert.equal((await threadsThere()).length, before);
  // This computer, named, is this one still.
  assert.ok((await mac.person("computers.list")).computers.some((it) => it.here));
});

test("the person's window lists, starts and stops a chat there, with no agent between", async () => {
  const there = async (method, params = {}) => {
    const answer = await fetch(`${mac.ready.url}/rpc`, {
      method: "POST",
      headers: { authorization: `Bearer ${mac.ready.person}` },
      body: JSON.stringify({ jsonrpc: "2.0", id: 1, method, params, host: far.id }),
    });
    const { result, error } = await answer.json();
    if (error) throw new Error(`${method}: ${error.message}`);
    return result;
  };
  assert.ok((await there("providers.list")).providers.some((it) => it.id === "mock"));
  await there("projects.list");
  const { thread } = await there("threads.start", {
    provider: "mock",
    cwd: windows.root,
    text: "hi",
  });
  assert.ok((await there("threads.list")).threads.some((it) => it.id === thread.id));
  await there("threads.send", { threadId: thread.id, text: "and more" });
  await there("threads.stop", { threadId: thread.id });
  assert.ok((await threadsThere()).some((it) => it.id === thread.id));
});

const words = new TextDecoder();
const text = new TextEncoder();

/**
 * A computer of the person's that speaks the line by hand, so that it says what a hub never would: it signs in with a key of
 * its own, joins Windows with its credential, asks to be let in, and then sends calls written here.
 */
async function byHand(name) {
  const pair = generateKeyPairSync("x25519");
  const person = await on.device(name, pair);
  const { computers } = (await person.call("/v1/computers")).json;
  const to = computers.find((it) => it.name === "Windows PC");
  const joined = await person.call(`/v1/sessions/${to.session}/join`, {
    method: "POST",
    body: { public_key: person.key },
  });
  assert.equal(joined.status, 200, joined.text);
  const key = {
    privateKey: await crypto.subtle.importKey(
      "pkcs8",
      pair.privateKey.export({ type: "pkcs8", format: "der" }),
      "X25519",
      false,
      ["deriveBits"],
    ),
    publicKey: new Uint8Array(Buffer.from(person.key, "base64url")),
  };
  const socket = new WebSocket(`${on.relayUrl}/v1/session/${to.session}`, [
    "intra.relay.v1",
    `intra.token.${joined.json.token}`,
  ]);
  socket.binaryType = "arraybuffer";
  const inbox = [];
  socket.onmessage = ({ data }) =>
    inbox.push(typeof data === "string" ? JSON.parse(data) : new Uint8Array(data));
  const next = async () => {
    await until("a message", () => inbox.length, 5_000);
    return inbox.shift();
  };
  await next();
  const send = (body) => socket.send(Buffer.concat([Buffer.from([0, 0, 0, 1]), body]));
  const hub = new Uint8Array(Buffer.from(to.key, "base64url"));
  const asking = await ask(prologue(to.session, person.id), key, hub);
  send(asking.message);
  const met = await asking.answered(await next());
  const say = async (...frames) => send(await met.out.seal(Buffer.concat(frames)));
  const hear = async () => [...framesOf(await met.back.open(await next()))];
  await say(
    frame(5, 0, Buffer.concat([Buffer.from(joined.json.grant, "base64url"), text.encode(name)])),
  );
  assert.equal((await hear())[0].kind, 6);
  let number = 0;
  /** The hub's answer to one call, its error or its result. */
  const call = async (message) => {
    number += 1;
    await say(frame(2, number, text.encode(JSON.stringify({ jsonrpc: "2.0", id: 1, ...message }))));
    for (;;) {
      const found = (await hear()).find((it) => it.kind === 2 && it.call === number);
      if (found) return JSON.parse(words.decode(found.bytes));
    }
  };
  return { call, close: () => socket.close() };
}

test("over the line: an agent's call is never taken for the person's, and no call is passed on", async () => {
  const computer = await byHand("By hand");
  const by = { kind: "agent", thread: "t", permission: "ask", plan: false };
  const refused = async (message, why) => {
    const { error, result } = await computer.call(message);
    assert.ok(error, `${message.method}: ${JSON.stringify(result)}`);
    assert.match(error.message, why, message.method);
  };
  // With no `by` it is that computer's person, who may what a paired phone may.
  assert.ok((await computer.call({ method: "theme.get", params: {} })).result);
  // With one, only the routes made for another computer.
  await refused({ method: "theme.get", params: {}, by }, /agent on another computer/);
  await refused({ method: "tasks.add", params: { title: "no" }, by }, /agent on another computer/);
  await refused({ method: "providers.install", params: {}, by }, /agent on another computer/);
  // One that can't be read, or says it is someone else, is not taken for the person.
  for (const wrong of [{ kind: "person" }, {}, "agent", { kind: "agent", plan: "no" }])
    await refused({ method: "threads.list", params: {}, by: wrong }, /by: it can't be read/);
  await refused({ method: "phone.get", params: {} }, /only the person, at this Mac/);
  await refused({ method: "threads.list", params: {}, host: far.id }, /passes no call on/);
  await refused(
    { method: "threads.start", params: { provider: "mock", cwd: on.dir, permission: "full" }, by },
    /more than this chat may do/,
  );
  computer.close();
});

test("a computer of another account is not there, and can't join this one's", async () => {
  const { call } = await agent();
  const theirs = await on.stranger();
  await assert.rejects(
    call("threads_list", { computer: theirs.key }),
    /no computer of this account/,
  );
  const { computers } = (await (await on.device("Looking")).call("/v1/computers")).json;
  const { status } = await theirs.call(`/v1/sessions/${computers[0].session}/join`, {
    method: "POST",
    body: { public_key: theirs.key },
  });
  assert.equal(status, 404);
});

test("a computer that stands still or whose network went is told within seconds, and comes back", async () => {
  const { call } = await agent();
  const there = async () => (await call("computers_list")).computers.find((it) => !it.here).on;
  const list = () => call("threads_list", { computer: far.id });
  const timed = async (what, run) => {
    const from = Date.now();
    const got = await run().then(
      () => "answered",
      (error) => error.message,
    );
    const ms = Date.now() - from;
    console.log(`# ${what}: ${(ms / 1000).toFixed(1)} s: ${got}`);
    return { got, ms };
  };
  // A slow answer from a computer that is there is not a gone one.
  const { thread } = await call("threads_start", {
    computer: far.id,
    provider: "mock",
    cwd: on.dir,
    text: "/wait",
  });
  const slow = await timed("a call that waits 30 s there", () =>
    call("threads_wait", { computer: far.id, threadId: thread.id, timeoutMs: 30_000 }),
  );
  assert.equal(slow.got, "answered");
  assert.ok(slow.ms >= 30_000);
  await call("threads_stop", { computer: far.id, threadId: thread.id });

  for (const [what, go] of [
    ["its hub stands still", (still) => windows.hold(still)],
    ["its network went", (gone) => windows.offline(gone)],
  ]) {
    await until("it on", there);
    await list();
    await go(true);
    try {
      const open = await timed(`${what}, a call on the open line`, list);
      assert.match(open.got, /stopped answering/);
      assert.ok(open.ms < 20_000);
      const anew = await timed(`${what}, the next call`, list);
      assert.match(anew.got, /did not answer|stopped answering|is off/);
      assert.ok(anew.ms < 25_000);
      const from = Date.now();
      assert.equal(await there(), false);
      console.log(
        `# ${what}, the list says off after ${((Date.now() - from) / 1000).toFixed(1)} s`,
      );
    } finally {
      await go(false);
    }
    const from = Date.now();
    await until(
      "it again",
      () =>
        list().then(
          () => true,
          () => false,
        ),
      60_000,
    );
    console.log(`# ${what}, back after ${((Date.now() - from) / 1000).toFixed(1)} s`);
    // And asked by the list alone, with the line up.
    await go(true);
    try {
      const from = Date.now();
      assert.equal(await there(), false);
      console.log(
        `# ${what}, line up, the list says off after ${((Date.now() - from) / 1000).toFixed(1)} s`,
      );
    } finally {
      await go(false);
    }
    await until("it on again", there, 60_000);
  }
});

test("a computer that is off says so, and one that was removed is out at once", async () => {
  const { call } = await agent();
  await call("threads_list", { computer: far.id });
  const { devices } = await windows.person("phone.get");
  await windows.person("phone.unpair", { id: devices.find((it) => it.name === "Mac").id });
  await assert.rejects(
    until("a refusal", () => call("threads_list", { computer: far.id }).then(() => null)),
    /removed at the hub/,
  );
  await windows.stop();
  windows = undefined;
  await assert.rejects(
    until("off", () => call("threads_list", { computer: far.id }).then(() => null)),
    /is off/,
  );
});
