// Black box: a fake GitHub and Google, browsers and devices against the Worker running here. Run with `npm test`.
import assert from "node:assert/strict";
import { verify } from "node:crypto";
import { after, before, describe, test } from "node:test";
import { setTimeout as sleep } from "node:timers/promises";
import {
  accounts,
  addDevice,
  authenticator,
  BASE,
  grantOf,
  heldKey,
  relayKeys,
  signIn,
} from "./harness.js";
import { connect, fromClient, fromHost, read, relay } from "../../relay/test/harness.js";

let on;
before(async () => (on = await accounts()));
after(() => on.stop());

const POST = (body) => ({ method: "POST", body });
const DELETE = { method: "DELETE" };
const rows = async (sql, ...values) =>
  (
    await on.db
      .prepare(sql)
      .bind(...values)
      .all()
  ).results;
const claimsOf = (token) => {
  const [head, body, signature] = token.split(".");
  assert.ok(
    verify(
      null,
      Buffer.from(`${head}.${body}`),
      relayKeys.publicKey,
      Buffer.from(signature, "base64url"),
    ),
  );
  return JSON.parse(Buffer.from(body, "base64url"));
};
/** A code as a device gets it, and a poll with it. */
async function code(device = on.visitor()) {
  const got = await device.request("/v1/device/code", { method: "POST", origin: undefined });
  assert.equal(got.status, 200, got.text);
  const held = heldKey(got.json);
  const poll = (body = {}) =>
    device.request("/v1/device/token", {
      method: "POST",
      origin: undefined,
      body: { device_code: got.json.device_code, name: "Box", ...held, ...body },
    });
  return { ...got.json, poll, device };
}
const answered = (response, status, error) => {
  assert.equal(response.status, status, response.text);
  if (error) assert.equal(response.json.error, error);
};

describe("signing in", { concurrency: true }, () => {
  test("GitHub and Google, each its own way in, and as little kept as can be", async () => {
    const github = await signIn(on, "ann", "github");
    const google = await signIn(on, "bea", "google");
    assert.equal(github.authorize.searchParams.get("scope"), "user:email");
    assert.equal(google.authorize.searchParams.get("scope"), "openid email");

    assert.match((await github.browser.request("/")).text, /ann@example\.test/);
    assert.match((await google.browser.request("/")).text, /bea@example\.test/);
    const kept = await rows(
      'SELECT a.* FROM account a JOIN "user" u ON u.id = a."userId" WHERE u.email IN (?, ?)',
      "ann@example.test",
      "bea@example.test",
    );
    assert.equal(kept.length, 2);
    for (const a of kept)
      assert.deepEqual([a.accessToken, a.refreshToken, a.idToken], [null, null, null]);
    for (const s of await rows("SELECT * FROM session"))
      assert.deepEqual([s.ipAddress, s.userAgent], ["", ""]);

    const session = github.browser.set.find((c) => c.includes("session_token="));
    for (const part of [/^__Secure-/, /HttpOnly/i, /Secure/i, /SameSite=Lax/i])
      assert.match(session, part);
  });

  test("a caller cannot ask a provider for more, or come back with a state of their own", async () => {
    const visitor = on.visitor();
    const start = await visitor.request(
      "/api/auth/sign-in/social",
      POST({ provider: "github", callbackURL: "/", scopes: ["repo"] }),
    );
    assert.equal(new URL(start.json.url).searchParams.get("scope"), "user:email");
    const forged = await on
      .visitor()
      .request(
        `/api/auth/callback/github?code=eve&state=${new URL(start.json.url).searchParams.get("state")}`,
      );
    assert.equal(
      (await rows('SELECT id FROM "user" WHERE email = ?', "eve@example.test")).length,
      0,
      forged.text,
    );
  });

  test("an email a provider has not checked opens nobody's account", async () => {
    await signIn(on, "ivy", "github");
    for (const provider of ["github", "google"]) {
      const other = on.visitor();
      const start = await other.request(
        "/api/auth/sign-in/social",
        POST({ provider, callbackURL: "/" }),
      );
      const state = new URL(start.json.url).searchParams.get("state");
      const back = await other.request(
        `/api/auth/callback/${provider}?code=ivy~unverified&state=${state}`,
      );
      assert.match(back.headers.get("location"), /error=/, provider);
      assert.doesNotMatch((await other.request("/")).text, /ivy@/);
    }
  });

  test("the same checked email at either provider is one account", async () => {
    for (const [name, first, then] of [
      ["abe", "github", "google"],
      ["bo", "google", "github"],
    ]) {
      await signIn(on, name, first);
      const { browser, back } = await signIn(on, name, then);
      assert.doesNotMatch(back.headers.get("location"), /error=/, then);
      assert.match((await browser.request("/")).text, new RegExp(`${name}@`));
      const ways = await rows(
        'SELECT a."providerId", a."userId", a."accessToken", a."refreshToken", a."idToken" FROM account a JOIN "user" u ON u.id = a."userId" WHERE u.email = ? ORDER BY a."providerId"',
        `${name}@example.test`,
      );
      assert.deepEqual(
        ways.map((w) => w.providerId),
        ["github", "google"],
      );
      assert.equal(ways[0].userId, ways[1].userId);
      for (const w of ways)
        assert.deepEqual([w.accessToken, w.refreshToken, w.idToken], [null, null, null]);
    }
  });

  test("an email nobody has shown to be theirs makes no account, and keeps its owner out of none", async () => {
    for (const provider of ["github", "google"]) {
      const { browser, back } = await signIn(on, "una~unverified", provider);
      assert.match(back.headers.get("location"), /error=unable_to_create_user/);
      assert.doesNotMatch((await browser.request("/")).text, /una@/);
    }
    assert.match((await (await signIn(on, "una")).browser.request("/")).text, /una@/);
  });

  test("nobody makes us keep more than they need", async () => {
    const { browser } = await signIn(on, "max");
    const add = async (more = {}) => {
      const options = (await browser.request("/api/auth/passkey/generate-register-options")).json;
      return browser.request(
        "/api/auth/passkey/verify-registration",
        POST({ response: authenticator().create(options), ...more }),
      );
    };
    answered(await add({ name: "x".repeat(20_000) }), 413, "too_big");
    const added = await add({ name: "x".repeat(200) });
    answered(added, 200);
    const [kept] = await rows("SELECT * FROM passkey WHERE id = ?", added.json.id);
    assert.ok(!JSON.stringify(kept).includes("xxx"), "a name we never asked for");
    const { userId, ...rest } = kept;
    const columns = Object.keys(rest);
    for (let n = 1; n < 20; n++)
      await rows(
        `INSERT INTO passkey ("userId", ${columns.map((it) => `"${it}"`).join(", ")}) VALUES (?, ${columns.map(() => "?").join(", ")})`,
        userId,
        ...columns.map((it) => (/^(id|credentialID)$/.test(it) ? `${n}${rest[it]}` : rest[it])),
      );
    answered(await add(), 409, "too_many_passkeys");
    answered(
      await on.visitor().request("/api/auth/passkey/verify-registration", POST({})),
      401,
      "unauthorized",
    );
  });

  test("after signing in one comes back here, never elsewhere", async () => {
    const start = (callbackURL) =>
      on.visitor().request("/api/auth/sign-in/social", POST({ provider: "github", callbackURL }));
    answered(await start("/device?user_code=ABCD2345"), 200);
    for (const elsewhere of [
      "https://evil.test/",
      "//evil.test/",
      "/\\evil.test",
      "/.//evil.test",
      "/device?user_code=A&error=x",
      "/web/.././/evil.test",
      `/device?user_code=${"A".repeat(10_000)}`,
      undefined,
    ])
      answered(await start(elsewhere), 403, "bad_callback");
    // Told of a failure, it leads on from there all the same, and the next try doesn't bring the old word along.
    const again = await on.visitor().request("/device?user_code=ABCD2345&error=access_denied");
    assert.match(again.text, /data-back="\/device\?user_code=ABCD2345"/);
    const page = await on.visitor().request("/device?user_code=%22%3E%3Cb%3E");
    assert.doesNotMatch(page.text, /"><b>/);
    assert.match(page.headers.get("content-security-policy"), /form-action 'self'/);
  });

  test("without a real secret or an https address it answers nothing", async () => {
    for (const vars of [
      { BETTER_AUTH_SECRET: "" },
      { BETTER_AUTH_SECRET: "short" },
      { BASE_URL: "http://accounts.test" },
    ]) {
      const bad = await accounts(vars);
      try {
        for (const path of ["/", "/v1/devices", "/api/auth/callback/github"])
          answered(await bad.visitor().request(path), 500, "server_error");
      } finally {
        await bad.stop();
      }
    }
  });

  test("a provider with no id is not offered and signs nobody in", async () => {
    const some = await accounts({ GITHUB_CLIENT_ID: "" });
    try {
      const page = (await some.visitor().request("/")).text;
      assert.match(page, /data-provider="google"/);
      assert.doesNotMatch(page, /github/i);
      const tried = await some
        .visitor()
        .request("/api/auth/sign-in/social", POST({ provider: "github", callbackURL: "/" }));
      assert.equal(tried.status, 404);
      await signIn(some, "gil", "google");
    } finally {
      await some.stop();
    }
  });

  test("a passkey signs in; another origin or no check of the person does not", async () => {
    const { browser } = await signIn(on, "pat");
    const key = authenticator();
    const options = (await browser.request("/api/auth/passkey/generate-register-options")).json;
    assert.equal(options.authenticatorSelection.userVerification, "required");
    answered(
      await browser.request(
        "/api/auth/passkey/verify-registration",
        POST({ response: key.create(options) }),
      ),
      200,
    );

    const attempt = async (how) => {
      const visitor = on.visitor();
      const asked = (await visitor.request("/api/auth/passkey/generate-authenticate-options")).json;
      const got = await visitor.request(
        "/api/auth/passkey/verify-authentication",
        POST({ response: key.get(asked, how) }),
      );
      return { got, visitor };
    };
    const good = await attempt();
    answered(good.got, 200);
    assert.match((await good.visitor.request("/")).text, /pat@example\.test/);
    assert.notEqual((await attempt({ origin: "https://evil.test" })).got.status, 200);
    assert.notEqual((await attempt({ userVerified: false })).got.status, 200);
  });

  test("pages of others can do nothing with a cookie", async () => {
    const { browser } = await signIn(on, "cora");
    const device = await addDevice(on, browser);
    const flow = await code();
    await browser.request(`/device?user_code=${flow.user_code}`);
    for (const origin of ["https://evil.test", "null", undefined]) {
      answered(
        await browser.request("/api/auth/device/approve", {
          ...POST({ userCode: flow.user_code }),
          origin,
        }),
        403,
      );
      answered(await browser.request("/api/auth/sign-out", { ...POST({}), origin }), 403);
      answered(
        await browser.request(`/v1/devices/${device.id}`, { ...DELETE, origin }),
        403,
        "bad_origin",
      );
    }
    answered(await flow.poll(), 400, "authorization_pending");
    const page = await browser.request("/");
    assert.match(page.headers.get("content-security-policy"), /frame-ancestors 'none'/);
    assert.equal(page.headers.get("cache-control"), "no-store, no-transform");
    answered(await browser.request("/api/auth/sign-out", POST({})), 200);
    answered(await browser.request("/v1/devices"), 401, "unauthorized");
  });

  test("signed out everywhere, no browser of the person's is signed in, and another person's still is", async () => {
    const { browser } = await signIn(on, "lena");
    const { browser: phone } = await signIn(on, "lena");
    const { browser: other } = await signIn(on, "omar");
    answered(await phone.request("/v1/devices"), 200);
    answered(
      await browser.request("/api/auth/revoke-sessions", {
        ...POST({}),
        origin: "https://evil.test",
      }),
      403,
    );
    answered(await phone.request("/v1/devices"), 200);
    answered(await browser.request("/api/auth/revoke-sessions", POST({})), 200);
    for (const gone of [browser, phone])
      answered(await gone.request("/v1/devices"), 401, "unauthorized");
    answered(await other.request("/v1/devices"), 200);
  });

  test("a device's name is shown as text", async () => {
    const { browser } = await signIn(on, "tess");
    await addDevice(on, browser, '<img src=x onerror="1">');
    assert.doesNotMatch((await browser.request("/")).text, /<img/);
  });

  test("only what is listed answers", async () => {
    const { browser } = await signIn(on, "olga");
    for (const path of [
      "get-session",
      "list-sessions",
      "update-user",
      "delete-user",
      "link-social",
      "list-accounts",
      "get-access-token",
      "device",
      "device/code",
      "device/token",
      "sign-up/email",
      "sign-in/email",
      "passkey/update-passkey",
      "constructor",
    ])
      for (const method of ["GET", "POST"])
        answered(await browser.request(`/api/auth/${path}`, { method }), 404, "not_found");
  });
});

describe("the device flow", { concurrency: true }, () => {
  test("approved in a browser, the device gets a credential of its own, once", async () => {
    const { browser } = await signIn(on, "dee");
    const flow = await code();
    assert.equal(flow.verification_uri, `${BASE}/device`);
    assert.match(flow.user_code, /^[A-Z0-9]{8}$/);
    answered(await flow.poll(), 400, "authorization_pending");
    assert.match(
      (await browser.request(`/device?user_code=${flow.user_code}`)).text,
      new RegExp(flow.user_code),
    );
    answered(
      await browser.request("/api/auth/device/approve", POST({ userCode: flow.user_code })),
      200,
    );
    await sleep(1100);
    answered(await flow.poll({ public_key: "short" }), 400, "invalid_public_key");
    answered(await flow.poll({ name: " " }), 400, "invalid_request");
    // Somebody else's key, a proof for another code or another service, and a key that agrees with nothing.
    const other = heldKey(flow);
    answered(await flow.poll({ public_key: other.public_key }), 400, "invalid_proof");
    answered(await flow.poll({ proof: heldKey(await code()).proof }), 400, "invalid_proof");
    answered(await flow.poll({ public_key: "A".repeat(43) }), 400, "invalid_proof");
    const elsewhere = heldKey(flow, undefined, "https://accounts.example");
    answered(await flow.poll(elsewhere), 400, "invalid_proof");
    const got = await flow.poll({ name: "Living room" });
    answered(got, 200);
    assert.equal(got.json.account.email, "dee@example.test");
    answered(await flow.poll(), 400, "invalid_grant");

    // The browser's session is the only one: the device's never left, and is gone.
    const sessions = await rows(
      'SELECT s.id FROM session s JOIN "user" u ON u.id = s."userId" WHERE u.email = ?',
      "dee@example.test",
    );
    assert.equal(sessions.length, 1);
    const [stored] = await rows("SELECT * FROM device WHERE id = ?", got.json.device_id);
    assert.ok(
      !JSON.stringify(stored).includes(got.json.credential.slice(10)),
      "only its hash is kept",
    );
  });

  test("a wrong code, a denied one and one that is someone else's", async () => {
    const { browser } = await signIn(on, "walt");
    const flow = await code();
    answered(await flow.poll({ device_code: "not-the-code" }), 400, "invalid_proof");
    assert.match(
      (await browser.request("/device?user_code=ZZZZZZZZ")).text,
      /wrong or has expired/,
    );
    answered(
      await browser.request("/api/auth/device/approve", POST({ userCode: "ZZZZZZZZ" })),
      400,
    );

    await browser.request(`/device?user_code=${flow.user_code}`);
    const other = (await signIn(on, "mallory")).browser;
    await other.request(`/device?user_code=${flow.user_code}`);
    answered(
      await other.request("/api/auth/device/approve", POST({ userCode: flow.user_code })),
      403,
    );
    answered(await other.request("/api/auth/device/deny", POST({ userCode: flow.user_code })), 403);
    answered(
      await on.visitor().request("/api/auth/device/approve", POST({ userCode: flow.user_code })),
      401,
    );
    answered(await flow.poll(), 400, "authorization_pending");

    answered(
      await browser.request("/api/auth/device/deny", POST({ userCode: flow.user_code })),
      200,
    );
    await sleep(1100);
    answered(await flow.poll(), 400, "access_denied");
  });

  test("an expired code is no use to anyone", async () => {
    const brief = await accounts({ DEVICE_CODE_SECONDS: "1" });
    try {
      const { browser } = await signIn(brief, "eva");
      const device = brief.visitor();
      const got = (await device.request("/v1/device/code", { method: "POST" })).json;
      await browser.request(`/device?user_code=${got.user_code}`);
      await sleep(1200);
      assert.match(
        (await browser.request(`/device?user_code=${got.user_code}`)).text,
        /wrong or has expired/,
      );
      answered(
        await browser.request("/api/auth/device/approve", POST({ userCode: got.user_code })),
        400,
      );
      answered(
        await device.request(
          "/v1/device/token",
          POST({ device_code: got.device_code, name: "Box", ...heldKey(got) }),
        ),
        400,
        "expired_token",
      );
    } finally {
      await brief.stop();
    }
  });
});

describe("devices and sessions", { concurrency: true }, () => {
  test("listed with their keys; removal ends a credential at once", async () => {
    const { browser } = await signIn(on, "lee");
    const mac = await addDevice(on, browser, "Mac");
    const phone = await addDevice(on, browser, "Phone");
    const list = (await phone.call("/v1/devices")).json;
    assert.deepEqual(list.devices.map((d) => [d.name, d.publicKey]).sort(), [
      ["Mac", mac.key],
      ["Phone", phone.key],
    ]);
    assert.equal(list.self, phone.id);
    assert.ok(!JSON.stringify(list).match(/credential|hash/i));
    assert.match((await browser.request("/")).text, /up to 15 minutes/);

    answered(await mac.call(`/v1/devices/${phone.id}`, DELETE), 403, "forbidden");
    answered(await browser.request(`/v1/devices/${phone.id}`, DELETE), 200);
    answered(await phone.call("/v1/devices"), 401, "unauthorized");
    answered(await phone.call("/v1/sessions", POST()), 401, "unauthorized");
    answered(await mac.call(`/v1/devices/${mac.id}`, DELETE), 200);
    answered(await mac.call("/v1/devices"), 401, "unauthorized");
  });

  test("a lease and a join give the relay's tokens; a renewal keeps the number", async () => {
    const { browser } = await signIn(on, "sam");
    const mac = await addDevice(on, browser, "Mac");
    const box = await addDevice(on, browser, "Box");
    const made = await mac.call("/v1/sessions", POST());
    answered(made, 201);
    const sid = made.json.id;
    assert.ok(Buffer.from(sid, "base64url").length >= 16);

    const lease = (await mac.call(`/v1/sessions/${sid}/lease`, POST())).json;
    const host = claimsOf(lease.token);
    assert.equal(lease.provider, "github");
    assert.deepEqual(
      { ...host, iat: 0, exp: host.exp - host.iat },
      { sub: mac.account.id, dev: mac.id, role: "host", sid, epoch: 1, iat: 0, exp: 900 },
    );
    // Another computer of the account joins it as itself: by the key it signed in with, and no other.
    const joined = await box.call(`/v1/sessions/${sid}/join`, POST({ public_key: box.key }));
    answered(joined, 200);
    const guest = claimsOf(joined.json.token);
    assert.deepEqual(
      [guest.sub, guest.dev, guest.role, guest.sid],
      [mac.account.id, box.id, "client", sid],
    );
    const until = Number(Buffer.from(joined.json.grant, "base64url").readBigUInt64BE(32));
    assert.equal(
      joined.json.grant,
      grantOf(Buffer.from(lease.grants, "base64url"), box.id, box.key, until),
    );
    for (const key of [mac.key, "k".repeat(43)])
      answered(
        await box.call(`/v1/sessions/${sid}/join`, POST({ public_key: key })),
        403,
        "not_your_key",
      );
    answered(
      await mac.call(`/v1/sessions/${sid}/join`, POST({ public_key: mac.key })),
      403,
      "own_session",
    );

    const renewed = (await mac.call(`/v1/sessions/${sid}/renew`, POST({ epoch: 1 }))).json;
    assert.equal(claimsOf(renewed.token).epoch, 1);
    assert.equal(renewed.grants, lease.grants);
    assert.equal(Buffer.from(lease.grants, "base64url").length, 32);
    answered(await box.call(`/v1/sessions/${sid}/renew`, POST({ epoch: 1 })), 409, "stale_lease");
    // Another device of the same person neither takes it over nor ends it.
    answered(await box.call(`/v1/sessions/${sid}/lease`, POST()), 404, "not_found");
    answered(await box.call(`/v1/sessions/${sid}`, DELETE), 404, "not_found");
    // It is called as its computer is now, and keeps its name when that says none.
    const again = POST({ name: "Ada's Mac" });
    assert.equal((await mac.call(`/v1/sessions/${sid}/lease`, again)).json.epoch, 2);
    const names = async () => (await mac.call("/v1/devices")).json.devices.map((d) => d.name);
    assert.deepEqual((await names()).sort(), ["Ada's Mac", "Box"]);
    answered(await mac.call(`/v1/sessions/${sid}/renew`, POST({ epoch: 1 })), 409, "stale_lease");
    assert.deepEqual(
      (await mac.call("/v1/sessions")).json.sessions.map((s) => [s.id, s.host, s.epoch]),
      [[sid, mac.id, 2]],
    );
    // Removed, it takes the session along.
    answered(await browser.request(`/v1/devices/${mac.id}`, DELETE), 200);
    answered(await browser.request(`/v1/sessions/${sid}/join`, POST()), 404, "not_found");
  });

  test("20 leases asked for at once get 20 different numbers", async () => {
    const { browser } = await signIn(on, "tom");
    const mac = await addDevice(on, browser);
    const sid = (await mac.call("/v1/sessions", POST())).json.id;
    const got = await Promise.all(
      Array.from({ length: 20 }, () => mac.call(`/v1/sessions/${sid}/lease`, POST())),
    );
    assert.deepEqual(
      got.map((g) => g.json.epoch).sort((a, b) => a - b),
      Array.from({ length: 20 }, (_, n) => n + 1),
    );
  });

  test("another account is refused on every route", async () => {
    const owner = (await signIn(on, "olive")).browser;
    const thief = (await signIn(on, "thief")).browser;
    const mac = await addDevice(on, owner);
    const bad = await addDevice(on, thief);
    const sid = (await mac.call("/v1/sessions", POST())).json.id;
    await mac.call(`/v1/sessions/${sid}/lease`, POST());

    for (const [path, options] of [
      [`/v1/sessions/${sid}/lease`, POST()],
      [`/v1/sessions/${sid}/join`, POST()],
      [`/v1/sessions/${sid}/renew`, POST({ epoch: 1 })],
      [`/v1/sessions/${sid}`, DELETE],
    ]) {
      answered(await bad.call(path, options), 404, "not_found");
      // A browser holds no device: it touches no session, and joins only its own person's (below).
      if (path.endsWith("/join")) answered(await thief.request(path, options), 404, "not_found");
      else {
        answered(await thief.request(path, options), 403, "device_only");
        answered(await owner.request(path, options), 403, "device_only");
      }
    }
    answered(await bad.call(`/v1/devices/${mac.id}`, DELETE), 403, "forbidden");
    answered(await thief.request(`/v1/devices/${mac.id}`, DELETE), 404, "not_found");
    assert.deepEqual((await bad.call("/v1/sessions")).json.sessions, []);
    assert.deepEqual(
      (await bad.call("/v1/devices")).json.devices.map((d) => d.id),
      [bad.id],
    );
    assert.doesNotMatch((await thief.request("/")).text, new RegExp(`olive|${mac.id}`));

    const passkey = authenticator();
    const options = (await owner.request("/api/auth/passkey/generate-register-options")).json;
    const added = await owner.request(
      "/api/auth/passkey/verify-registration",
      POST({ response: passkey.create(options) }),
    );
    assert.notEqual(
      (await thief.request("/api/auth/passkey/delete-passkey", POST({ id: added.json.id }))).status,
      200,
    );
    assert.equal((await rows("SELECT id FROM passkey WHERE id = ?", added.json.id)).length, 1);

    // Nothing of it moved.
    assert.deepEqual(
      (await mac.call("/v1/sessions")).json.sessions.map((s) => [s.id, s.epoch]),
      [[sid, 1]],
    );
  });

  test("without a good credential every route refuses", async () => {
    for (const [method, path] of [
      ["GET", "/v1/devices"],
      ["DELETE", "/v1/devices/x"],
      ["GET", "/v1/sessions"],
      ["POST", "/v1/sessions"],
      ["DELETE", "/v1/sessions/x"],
      ["POST", "/v1/sessions/x/lease"],
      ["POST", "/v1/sessions/x/join"],
      ["POST", "/v1/sessions/x/renew"],
    ])
      for (const authorization of [undefined, "Bearer nonsense", "Bearer intra_dev_nonsense", ""]) {
        const headers = authorization === undefined ? {} : { authorization };
        answered(await on.visitor().request(path, { method, headers }), 401, "unauthorized");
      }
  });
});

describe("limits on tries", { concurrency: true }, () => {
  const until429 = async (times, attempt) => {
    for (let n = 0; n < times; n++) assert.notEqual((await attempt()).status, 429, `try ${n + 1}`);
    assert.equal((await attempt()).status, 429);
  };

  test("sign-in, codes and tokens, each by address", async () => {
    const visitor = on.visitor();
    await until429(3, () =>
      visitor.request("/api/auth/sign-in/social", POST({ provider: "github", callbackURL: "/" })),
    );
    await until429(10, () => visitor.request("/v1/device/code", { method: "POST" }));
    await until429(60, () => visitor.request("/v1/device/token", POST({})));
    await until429(300, () => visitor.request("/v1/devices"));
    // Past the limit nothing more is written.
    const [before] = await rows("SELECT MAX(count) AS most FROM rate");
    for (let n = 0; n < 5; n++) answered(await visitor.request("/v1/devices"), 429, "too_many");
    assert.deepEqual(await rows("SELECT MAX(count) AS most FROM rate"), [before]);
    for (const row of await rows("SELECT key FROM rate"))
      assert.match(row.key, /^[0-9a-f]{64}$/, "no address is kept");
  });

  test("a flood from one address, before anything of ours is asked", async () => {
    const visitor = on.visitor();
    const seen = new Set();
    for (let n = 0; n < 31; n++) {
      const some = Array.from({ length: 20 }, () => visitor.request("/app.css"));
      for (const { status } of await Promise.all(some)) seen.add(status);
    }
    assert.deepEqual([...seen], [200, 429]);
    assert.equal((await on.visitor().request("/app.css")).status, 200);
  });

  test("guesses at a user code", async () => {
    const { browser } = await signIn(on, "gus");
    for (let n = 0; n < 5; n++)
      assert.match(
        (await browser.request(`/device?user_code=AAAAAAA${n + 2}`)).text,
        /wrong or has expired/,
      );
    assert.match((await browser.request("/device?user_code=AAAAAAA9")).text, /Too many tries/);
  });
});

test("the phone's page finds its person's computers and joins with their sign-in, from its own origin, and may do nothing else", async () => {
  const WEB = "https://my.accounts.test";
  const on = await accounts({ WEB_URL: WEB });
  try {
    const { browser } = await signIn(on, "wes");
    const mac = await addDevice(on, browser, "Mac");
    const sid = (await mac.call("/v1/sessions", { method: "POST", origin: undefined })).json.id;
    const key = "k".repeat(43);
    const join = (origin, body = JSON.stringify({ public_key: key })) =>
      browser.request(`/v1/sessions/${sid}/join`, { method: "POST", origin, body });
    const got = await join(WEB);
    assert.equal(got.status, 200);
    assert.equal(got.headers.get("access-control-allow-origin"), WEB);
    assert.equal(got.headers.get("access-control-allow-credentials"), "true");
    const claims = JSON.parse(Buffer.from(got.json.token.split(".")[1], "base64url"));
    assert.equal(claims.role, "client");
    assert.match(claims.dev, /^web-[A-Za-z0-9_-]{1,60}$/);
    // The same browser is the same device at the relay.
    const again = await join(WEB);
    assert.equal(
      JSON.parse(Buffer.from(again.json.token.split(".")[1], "base64url")).dev,
      claims.dev,
    );
    for (const origin of ["https://evil.test", undefined]) {
      const refused = await join(origin);
      assert.deepEqual([refused.status, refused.json.error], [403, "bad_origin"]);
      assert.equal(refused.headers.get("access-control-allow-origin"), null);
    }
    for (const body of ["{}", '{"public_key":"short"}'])
      answered(await join(WEB, body), 400, "invalid_public_key");
    // What it says of the page's key is made with the secret its computer got, and is over soon.
    const { grants } = (await mac.call(`/v1/sessions/${sid}/lease`, POST())).json;
    const until = Number(Buffer.from(got.json.grant, "base64url").readBigUInt64BE(32));
    const own = (at) => grantOf(Buffer.from(grants, "base64url"), claims.dev, key, at);
    assert.equal(got.json.grant, own(until));
    assert.ok(until > Date.now() / 1000 && until <= Date.now() / 1000 + 600);
    // hub/blood/trust/phones_tests.blood has the same one.
    assert.equal(
      grantOf(Buffer.alloc(32, 7), "web-a", "K", 2_000_000_000),
      "M8WW6SlenkETQYfS74HnbfdKfWmV0erFQ2hcRkCjHxkAAAAAdzWUAA",
    );
    // Which computers there are: those that host, once each, by the newest session of a key; nobody else's.
    const computers = async (visitor = browser, origin = WEB) =>
      visitor.request("/v1/computers", { origin });
    const other = await signIn(on, "eve");
    const hers = await addDevice(on, other.browser, "Hers");
    const theirs = (await hers.call("/v1/sessions", POST())).json.id;
    await hers.call(`/v1/sessions/${theirs}/lease`, POST());
    const listed = await computers();
    assert.equal(listed.headers.get("access-control-allow-origin"), WEB);
    assert.deepEqual(
      listed.json.computers.map(({ since: _, ...it }) => it),
      [{ session: sid, name: "Mac", key: mac.key }],
    );
    const newer = (await mac.call("/v1/sessions", POST())).json.id;
    await mac.call(`/v1/sessions/${newer}/lease`, POST());
    assert.deepEqual(
      (await computers()).json.computers.map((it) => it.session),
      [newer],
    );
    const unread = await computers(browser, "https://evil.test");
    assert.equal(unread.headers.get("access-control-allow-origin"), null);
    assert.equal((await computers(on.visitor())).status, 401);
    // No other route takes the page's origin, or lets it read.
    for (const path of ["/v1/sessions", `/v1/sessions/${sid}/lease`, `/v1/devices/${mac.id}`]) {
      const method = path.includes("devices") ? "DELETE" : "POST";
      const refused = await browser.request(path, { method, origin: WEB });
      assert.deepEqual([refused.status, refused.json.error], [403, "bad_origin"], path);
      assert.equal(refused.headers.get("access-control-allow-origin"), null);
    }
    // It may end its own sign-in, and no other site may.
    for (const origin of ["https://evil.test", undefined])
      answered(
        await browser.request("/v1/sign-out", { method: "POST", origin }),
        403,
        "bad_origin",
      );
    const leaving = (await signIn(on, "wes")).browser;
    answered(await leaving.request("/v1/sign-out", { method: "POST", origin: WEB }), 200);
    assert.equal((await computers(leaving)).status, 401);
    assert.equal((await computers()).status, 200);
    answered(await mac.call("/v1/sign-out", POST()), 404, "not_found");
    // Signed out, it is told so, and can read that it was.
    const out = await on
      .visitor()
      .request(`/v1/sessions/${sid}/join`, { method: "POST", origin: WEB });
    assert.equal(out.status, 401);
    assert.equal(out.headers.get("access-control-allow-origin"), WEB);
    // Signing in for the page ends there, whatever was asked for.
    const back = await browser.request("/web?next=https://evil.test/");
    assert.deepEqual([back.status, back.headers.get("location")], [302, `${WEB}/`]);
    assert.match((await on.visitor().request("/web")).text, /data-back="\/web"/);
    // What the computer uses is offered first, and nothing else said there is put in the page.
    const ways = async (path) => {
      const { text } = await on.visitor().request(path);
      return [...text.matchAll(/data-provider="(\w+)"|(on your computer uses)/g)].map(
        (it) => it[1] ?? "used",
      );
    };
    assert.deepEqual(await ways("/web"), ["github", "google"]);
    assert.deepEqual(await ways("/web?with=google"), ["used", "google", "github"]);
    assert.deepEqual(await ways("/web?with=github"), ["used", "github", "google"]);
    assert.deepEqual(await ways("/?with=google"), ["github", "google"]);
    assert.ok(!(await on.visitor().request('/web?with="><b>x')).text.includes("<b>x"));
  } finally {
    await on.stop();
  }
});

test("a body that doesn't say how long it is is read no further than the cap", async () => {
  const on = await accounts();
  try {
    let sent = 0;
    const endless = new ReadableStream({
      pull(to) {
        sent += 1024;
        if (sent > 64 * 1024) to.close();
        else to.enqueue(new Uint8Array(1024).fill(97));
      },
    });
    const { browser } = await signIn(on, "max");
    const refused = await browser.request("/v1/device/token", { method: "POST", body: endless });
    assert.deepEqual([refused.status, refused.json.error], [413, "too_big"]);
  } finally {
    await on.stop();
  }
});

test("with the real relay: tokens from here open it for a host and a client, and a frame passes", async () => {
  const r = await relay({
    KEYS: JSON.stringify({ test: relayKeys.publicKey.export({ format: "jwk" }).x }),
  });
  try {
    const { browser } = await signIn(on, "rae");
    const mac = await addDevice(on, browser, "Mac");
    const sid = (await mac.call("/v1/sessions", POST())).json.id;
    const host = await connect(
      r.url,
      sid,
      (await mac.call(`/v1/sessions/${sid}/lease`, POST())).json.token,
    );
    assert.deepEqual(await host.next(), { t: "welcome", clients: [] });
    const { token } = (
      await browser.request(`/v1/sessions/${sid}/join`, POST({ public_key: "k".repeat(43) }))
    ).json;
    const phone = claimsOf(token).dev;
    const c = await connect(r.url, sid, token);
    assert.deepEqual(await c.next(), { t: "welcome", host: { here: true, epoch: 1 } });
    assert.deepEqual(await host.next(), { t: "client", id: phone, here: true });
    c.send(fromClient(1, "hello"));
    assert.deepEqual(read(await host.next()), { from: phone, body: Buffer.from("hello") });
    host.send(fromHost(phone, "and back"));
    assert.equal(String(await c.next()), "and back");
    host.close();
    c.close();
  } finally {
    await r.stop();
  }
});
