// The Worker running here (Miniflare with a local D1), a fake GitHub and Google, a browser and a passkey.
import {
  createHash,
  createHmac,
  createPublicKey,
  diffieHellman,
  generateKeyPairSync,
  randomBytes,
  sign,
} from "node:crypto";
import { readdirSync, readFileSync } from "node:fs";
import { Miniflare, Response as WorkerResponse } from "miniflare";
import settings from "../cloudflare.config.ts";

/** https, so that cookies and origins are as they are in production. */
export const BASE = "https://accounts.test";

export const relayKeys = generateKeyPairSync("ed25519");

const b64 = (value) => Buffer.from(value).toString("base64url");

/** Both providers: the `code` of a callback names the person who signed in there. */
async function providers(request) {
  const url = new URL(request.url);
  const who = async () => new URLSearchParams(await request.text()).get("code");
  const email = (name) => `${name.split("~")[0]}@example.test`;
  const verified = (name) => !name.endsWith("~unverified");
  const bearer = request.headers
    .get("authorization")
    ?.replace(/^Bearer /i, "")
    .replace(/^token-of-/, "");
  if (url.href === "https://github.com/login/oauth/access_token") {
    const name = await who();
    return WorkerResponse.json({
      access_token: `token-of-${name}`,
      token_type: "bearer",
      scope: "user:email",
    });
  }
  if (url.href === "https://api.github.com/user")
    return WorkerResponse.json({
      id: `gh-${bearer}`,
      login: bearer,
      name: bearer,
      avatar_url: "https://example.test/a.png",
      email: null,
    });
  if (url.href === "https://api.github.com/user/emails")
    return WorkerResponse.json([
      { email: email(bearer), primary: true, verified: verified(bearer) },
    ]);
  if (url.href === "https://oauth2.googleapis.com/token") {
    const name = await who();
    const claims = {
      iss: "https://accounts.google.com",
      sub: `g-${name}`,
      email: email(name),
      email_verified: verified(name),
    };
    const id_token = `${b64(JSON.stringify({ alg: "RS256" }))}.${b64(JSON.stringify(claims))}.${b64("unchecked")}`;
    return WorkerResponse.json({
      access_token: `token-of-${name}`,
      refresh_token: "refresh",
      id_token,
      token_type: "Bearer",
    });
  }
  return new WorkerResponse("no network in tests", { status: 599 });
}

export async function accounts(vars = {}) {
  const base = vars.BASE_URL ?? BASE;
  const env = {
    BASE_URL: BASE,
    DEVICE_POLL_SECONDS: "1",
    BETTER_AUTH_SECRET: randomBytes(32).toString("base64url"),
    GITHUB_CLIENT_ID: "github-id",
    GITHUB_CLIENT_SECRET: "github-secret",
    GOOGLE_CLIENT_ID: "google-id",
    GOOGLE_CLIENT_SECRET: "google-secret",
    RELAY_KEY: JSON.stringify({ ...relayKeys.privateKey.export({ format: "jwk" }), kid: "test" }),
    ...vars,
  };
  const bindings = Object.fromEntries(
    Object.entries(env).map(([name, value]) => [name, { type: "text", value }]),
  );
  const mf = new Miniflare({
    cf: false,
    workers: [
      {
        config: {
          name: "accounts",
          compatibilityDate: settings.worker.compatibilityDate,
          compatibilityFlags: settings.worker.compatibilityFlags,
          manifest: {
            mainModule: "index.js",
            modules: {
              "index.js": {
                type: "esm",
                contents: readFileSync(
                  new URL(
                    "../.cloudflare/output/v1/workers/default/bundle/index.js",
                    import.meta.url,
                  ),
                  "utf8",
                ),
              },
            },
          },
          env: { ...settings.worker.env, ...bindings, DB: { type: "d1", id: "accounts" } },
        },
        dev: { outboundService: { type: "fetcher", handler: providers } },
      },
    ],
  });
  await mf.ready;
  const db = await mf.getD1Database("DB", "accounts");
  const migrations = new URL("../migrations/", import.meta.url);
  for (const file of readdirSync(migrations).sort()) {
    const sql = readFileSync(new URL(file, migrations), "utf8").replace(/^--.*$/gm, "");
    await db.batch(
      sql
        .split(";")
        .map((s) => s.trim())
        .filter(Boolean)
        .map((s) => db.prepare(s)),
    );
  }

  let addresses = 0;
  /** Someone at an address of their own, with their own cookies: a browser, or a program. */
  function visitor(address = `10.${addresses >> 8}.${addresses++ & 255}.1`) {
    const cookies = new Map();
    const set = [];
    async function request(path, options = {}) {
      const { method = "GET", body, headers = {} } = options;
      // Its own origin unless told otherwise; `origin: undefined` sends none.
      const origin = "origin" in options ? options.origin : base;
      const answer = await mf.dispatchFetch(new URL(path, base), {
        method,
        redirect: "manual",
        headers: {
          "cf-connecting-ip": address,
          ...(origin ? { origin } : {}),
          ...(cookies.size ? { cookie: [...cookies].map(([k, v]) => `${k}=${v}`).join("; ") } : {}),
          ...(body ? { "content-type": "application/json" } : {}),
          ...headers,
        },
        body:
          typeof body === "string" || body instanceof ReadableStream
            ? body
            : body && JSON.stringify(body),
        ...(body instanceof ReadableStream ? { duplex: "half" } : {}),
      });
      for (const line of answer.headers.getSetCookie()) {
        set.push(line);
        const [name, ...value] = line.split(";")[0].split("=");
        /max-age=0/i.test(line) ? cookies.delete(name) : cookies.set(name, value.join("="));
      }
      const text = await answer.text();
      let json;
      try {
        json = JSON.parse(text);
      } catch {}
      return { status: answer.status, headers: answer.headers, text, json };
    }
    return { request, cookies, set };
  }

  /** The Worker itself, for what passes a real browser's requests on to it. */
  const fetch = (path, init) => mf.dispatchFetch(new URL(path, base), init);
  /** The secret of a session's lease. */
  const grantsOf = (session) =>
    createHmac("sha256", env.BETTER_AUTH_SECRET)
      .update(`intra.accounts.v1 grants ${session}`)
      .digest();
  return { base, db, visitor, fetch, grantsOf, stop: () => mf.dispose() };
}

/** Signs `name` in at a fake provider, as a browser would. */
export async function signIn(on, name, provider = "github", browser = on.visitor()) {
  const start = await browser.request("/api/auth/sign-in/social", {
    method: "POST",
    body: { provider, callbackURL: "/" },
  });
  if (start.status !== 200) throw new Error(`sign-in ${start.status} ${start.text}`);
  const authorize = new URL(start.json.url);
  const state = authorize.searchParams.get("state");
  const back = await browser.request(`/api/auth/callback/${provider}?code=${name}&state=${state}`, {
    origin: undefined,
  });
  if (back.status !== 302) throw new Error(`callback ${back.status} ${back.text}`);
  return { browser, authorize, back };
}

/** What a device says of the key it holds: `code` as it got it. */
export function heldKey(code, pair = generateKeyPairSync("x25519"), at = BASE) {
  const service = createPublicKey({
    key: { kty: "OKP", crv: "X25519", x: code.service_key },
    format: "jwk",
  });
  const shared = diffieHellman({ privateKey: pair.privateKey, publicKey: service });
  return {
    public_key: pair.publicKey.export({ format: "jwk" }).x,
    proof: createHmac("sha256", shared)
      .update(`intra.accounts.v1 device ${at} ${code.device_code}`)
      .digest("base64url"),
  };
}

/** What the service says of a page's key, made with the secret a computer got with its lease (src/grant.ts). */
export function grantOf(secret, device, key, until = Math.floor(Date.now() / 1000) + 600) {
  const end = Buffer.alloc(8);
  end.writeBigUInt64BE(BigInt(until));
  const mac = createHmac("sha256", secret)
    .update(`intra.accounts.v1 grant ${device} ${key} ${until}`)
    .digest();
  return Buffer.concat([mac, end]).toString("base64url");
}

/** What a device asks for and gets through the device flow, approved in `browser`. */
export async function addDevice(on, browser, name = "Mac", pair) {
  const device = on.visitor();
  const code = (await device.request("/v1/device/code", { method: "POST", origin: undefined }))
    .json;
  await browser.request(`/device?user_code=${code.user_code}`);
  const approved = await browser.request("/api/auth/device/approve", {
    method: "POST",
    body: { userCode: code.user_code },
  });
  if (approved.status !== 200) throw new Error(`approve ${approved.status} ${approved.text}`);
  const held = heldKey(code, pair, on.base);
  const got = await device.request("/v1/device/token", {
    method: "POST",
    origin: undefined,
    body: { device_code: code.device_code, name, ...held },
  });
  if (got.status !== 200) throw new Error(`token ${got.status} ${got.text}`);
  const { device_id: id, credential, account } = got.json;
  const call = (path, options = {}) =>
    device.request(path, {
      origin: undefined,
      ...options,
      headers: { authorization: `Bearer ${credential}`, ...options.headers },
    });
  return { id, credential, account, key: held.public_key, call, code };
}

// CBOR, as much of it as a passkey's registration needs.
function cbor(value) {
  const head = (major, n) =>
    n < 24
      ? Buffer.from([(major << 5) | n])
      : n < 256
        ? Buffer.from([(major << 5) | 24, n])
        : Buffer.from([(major << 5) | 25, n >> 8, n & 255]);
  if (typeof value === "number") return value < 0 ? head(1, -1 - value) : head(0, value);
  if (typeof value === "string") return Buffer.concat([head(3, value.length), Buffer.from(value)]);
  if (Buffer.isBuffer(value)) return Buffer.concat([head(2, value.length), value]);
  const entries = value instanceof Map ? [...value] : Object.entries(value);
  return Buffer.concat([
    head(5, entries.length),
    ...entries.flatMap(([k, v]) => [cbor(k), cbor(v)]),
  ]);
}

/** A passkey in software. */
export function authenticator() {
  const { publicKey, privateKey } = generateKeyPairSync("ec", { namedCurve: "P-256" });
  const id = randomBytes(16);
  const rp = createHash("sha256").update(new URL(BASE).hostname).digest();
  const client = (type, challenge, origin) =>
    Buffer.from(JSON.stringify({ type, challenge, origin, crossOrigin: false }));
  const data = (flags, ...rest) => Buffer.concat([rp, Buffer.from([flags, 0, 0, 0, 0]), ...rest]);
  const present = 0x01;
  const verified = 0x04;
  const attested = 0x40;
  const answer = (response) => ({
    id: b64(id),
    rawId: b64(id),
    type: "public-key",
    clientExtensionResults: {},
    response,
  });
  return {
    create({ challenge }, { origin = BASE } = {}) {
      const { x, y } = publicKey.export({ format: "jwk" });
      const cose = new Map([
        [1, 2],
        [3, -7],
        [-1, 1],
        [-2, Buffer.from(x, "base64url")],
        [-3, Buffer.from(y, "base64url")],
      ]);
      const authData = data(
        present | verified | attested,
        Buffer.alloc(16),
        Buffer.from([0, id.length]),
        id,
        cbor(cose),
      );
      return answer({
        clientDataJSON: b64(client("webauthn.create", challenge, origin)),
        attestationObject: b64(cbor({ fmt: "none", attStmt: {}, authData })),
        transports: ["internal"],
      });
    },
    get({ challenge }, { origin = BASE, userVerified = true } = {}) {
      const clientData = client("webauthn.get", challenge, origin);
      const authData = data(present | (userVerified ? verified : 0));
      const signature = sign(
        "sha256",
        Buffer.concat([authData, createHash("sha256").update(clientData).digest()]),
        privateKey,
      );
      return answer({
        clientDataJSON: b64(clientData),
        authenticatorData: b64(authData),
        signature: b64(signature),
      });
    },
  };
}
