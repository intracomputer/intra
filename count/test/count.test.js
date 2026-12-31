import assert from "node:assert/strict";
import { after, test } from "node:test";
import { aNumber, count, today } from "./harness.js";

const good = () => ({
  number: aNumber(),
  version: "0.1.5",
  macos: "27.0",
  chip: "M3",
  browser: true,
  agent: false,
});
const w = await count();
after(() => w.stop());

test("one row a day for a number, with only the fields it knows", async () => {
  const m = good();
  assert.equal((await w.send({ ...m, page: "https://secret.example", name: "Ada" })).status, 204);
  assert.equal((await w.send({ ...m, browser: false, agent: true })).status, 204);
  assert.deepEqual(await w.rows(), [
    {
      number: m.number,
      day: today(),
      version: "0.1.5",
      macos: "27.0",
      chip: "M3",
      browser: 1,
      agent: 1,
    },
  ]);
});

test("a body that is not the message writes no row", async () => {
  const before = (await w.rows()).length;
  const m = good();
  const bad = [
    "",
    "null",
    "[]",
    "{",
    '"x"',
    "{}",
    { ...m, number: undefined },
    { ...m, number: m.number.toUpperCase() + "g" },
    { ...m, number: 7 },
    { ...m, version: "0.1.5'; DROP TABLE used" },
    { ...m, version: "<b>" },
    { ...m, macos: "27.0 (26A1)" },
    { ...m, chip: "M3 Pro Ada's Mac" },
    { ...m, browser: 1 },
    { ...m, agent: "yes" },
    { ...m, browser: false, agent: false },
  ];
  for (const body of bad) assert.equal((await w.send(body)).status, 400, JSON.stringify(body));
  assert.equal((await w.send({ ...m, page: "x".repeat(600) })).status, 413);
  assert.equal((await w.fetch("/v1/day")).status, 405);
  assert.equal((await w.rows()).length, before);
});

test("too many from one address are refused, IPv6 by its network", async () => {
  for (const address of [() => "203.0.113.9", (i) => `2001:db8:1:2:${i}::1`]) {
    const said = [];
    for (let i = 0; i < 22; i++) said.push((await w.send(good(), address(i))).status);
    assert.equal(said[19], 204);
    assert.equal(said[21], 429);
  }
  assert.equal((await w.send(good(), "203.0.113.10")).status, 204);
});

test("no address is kept anywhere", async () => {
  const all = await w.db.prepare("SELECT sql FROM sqlite_master WHERE type = 'table'").all();
  assert.doesNotMatch(JSON.stringify(all.results), /address|\bip\b/i);
  assert.doesNotMatch(JSON.stringify(await w.rows()), /203\.0|2001:db8|10\.0\.0/);
});

test("a stranger can't open the page, the owner's link does", async () => {
  const shut = await w.fetch("/");
  const text = await shut.text();
  assert.equal(shut.status, 401);
  assert.doesNotMatch(text, /const N=/);
  assert.equal(
    (await w.fetch("/", { headers: { cookie: "__Host-owner=" + "A".repeat(43) } })).status,
    401,
  );
  for (const key of ["", "x", "A".repeat(43)])
    assert.equal((await w.fetch("/in", { method: "POST", body: key })).status, 403);
  const opened = await w.fetch("/in", { method: "POST", body: w.key });
  assert.equal(opened.status, 204);
  const cookie = opened.headers.get("set-cookie");
  assert.match(cookie, /HttpOnly/);
  assert.match(cookie, /Secure/);
  const page = await w.fetch("/", { headers: { cookie: cookie.split(";")[0] } });
  assert.equal(page.status, 200);
  assert.equal(page.headers.get("cache-control"), "no-store");
  assert.match(await page.text(), /const N=/);
  const none = await count({ owner: false });
  assert.equal((await none.fetch("/in", { method: "POST", body: none.key })).status, 403);
  await none.stop();
});

test("after 90 days only the totals are left, and the page counts right", async () => {
  const own = await count();
  const [a, b, c, d] = [aNumber(), aNumber(), aNumber(), aNumber()];
  await own.seed([
    [a, 95],
    [b, 95, { agent: true }],
    [a, 20],
    [a, 10],
    [a, 0, { version: "0.1.6" }],
    [c, 20, { browser: false, agent: true }],
    [c, 17],
    [d, 2, { version: "0.1.4", chip: "M4" }],
    [d, 1, { version: "0.1.5", chip: "M4" }],
  ]);
  await own.night();
  const rows = await own.rows();
  assert.ok(rows.every((r) => r.day > today() - 90));
  assert.ok(!JSON.stringify(rows).includes(b));
  const old = (await own.rows("total")).filter((t) => t.day === today() - 95);
  assert.deepEqual(Object.fromEntries(old.map((t) => [t.what, t.count])), {
    agents: 0,
    both: 1,
    browser: 1,
    month: 2,
    week: 2,
  });
  assert.doesNotMatch(JSON.stringify(await own.rows("total")), /[0-9a-f]{32}/);

  const page = await (
    await own.fetch("/", { headers: { cookie: `__Host-owner=${own.key}` } })
  ).text();
  const n = JSON.parse(/const N=(.*?\]\});/.exec(page)[1]);
  assert.deepEqual(n.days[0], { day: today(), browser: 1, agents: 0, both: 0, week: 2, month: 3 });
  assert.deepEqual(n.came, { of: 2, back: 1 });
  assert.deepEqual(n.versions, [
    { name: "0.1.6", count: 1 },
    { name: "0.1.5", count: 1 },
  ]);
  assert.deepEqual(n.chips, [
    { name: "M4", count: 1 },
    { name: "M3", count: 1 },
  ]);
  assert.equal(n.days.at(-1).day, today() - 95);
  await own.stop();
});
