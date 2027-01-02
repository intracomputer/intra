/** Everything under /v1: what a device and the list of devices call. */
import { APIError } from "better-auth/api";
import { authFor, CLIENT_ID } from "./auth";
import type { Env } from "./env";
import { grant, grantsOf } from "./grant";
import { holds, serviceKey } from "./holds";
import { addressOf, body, limit, refuse } from "./http";
import { hex } from "./limit";
import { relayToken } from "./token";

const CREDENTIAL = "intra_dev_";
const DEVICES = 50;
/** One for each computer that phones reach. */
const SESSIONS = 20;

/** Who asks: a device with its credential, or a person in a browser with a cookie. */
interface Caller {
  user: string;
  device?: string;
  /** Of the person's sign-in in that browser. No secret. */
  signIn?: string;
}

const random = (bytes: number) =>
  btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(bytes))))
    .replace(/\+/g, "-")
    .replace(/\//g, "_")
    .replace(/=+$/, "");

const hashOf = async (secret: string) =>
  hex(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(secret)));

const KEY = /^[A-Za-z0-9_-]{43}$/;

/** The three calls the phone's page makes: which computers its person has, to join the session of one as a client, and to sign out. */
export const isOfPage = (path: string) =>
  path === "/v1/computers" ||
  path === "/v1/sign-out" ||
  /^\/v1\/sessions\/[A-Za-z0-9_-]{1,64}\/join$/.test(path);

async function caller(request: Request, env: Env, path: string): Promise<Caller> {
  const header = request.headers.get("Authorization");
  if (header !== null) {
    const credential = header.startsWith("Bearer ") ? header.slice(7) : "";
    const device = credential.startsWith(CREDENTIAL)
      ? await env.DB.prepare('SELECT id, "userId" AS user FROM device WHERE "credentialHash" = ?')
          .bind(await hashOf(credential))
          .first<{ id: string; user: string }>()
      : null;
    if (!device) return refuse(401, "unauthorized");
    return { user: device.user, device: device.id };
  }
  const session = await authFor(env).api.getSession({ headers: request.headers });
  if (!session) return refuse(401, "unauthorized");
  // A cookie goes along by itself, so what changes something must come from our own pages.
  const origin = request.headers.get("Origin");
  const ours = origin === env.BASE_URL || (origin === env.WEB_URL && isOfPage(path));
  if (request.method !== "GET" && !ours) refuse(403, "bad_origin");
  return { user: session.user.id, signIn: session.session.id };
}

export const listDevices = async (env: Env, user: string) =>
  (
    await env.DB.prepare(
      'SELECT id, name, "publicKey", "createdAt" FROM device WHERE "userId" = ? ORDER BY "createdAt", id',
    )
      .bind(user)
      .all<{ id: string; name: string; publicKey: string; createdAt: number }>()
  ).results;

/**
 * The computers a page can reach: each device that hosts a session, with the key it signed in with. One that signed in anew is there
 * once, by its newest session.
 */
const listComputers = async (env: Env, user: string) =>
  (
    await env.DB.prepare(
      `SELECT s.id AS session, d.name, d."publicKey" AS key, MAX(s."createdAt") AS since
       FROM "relaySession" s JOIN device d ON d.id = s."hostDevice" AND d."userId" = s."userId"
       WHERE s."userId" = ? AND s.epoch > 0 GROUP BY d."publicKey" ORDER BY since DESC, s.id`,
    )
      .bind(user)
      .all<{ session: string; name: string; key: string; since: number }>()
  ).results;

/** Who the account was made with. The other one, with the same checked email, opens it too; a passkey is none of them. */
const providerOf = async (env: Env, user: string) =>
  (
    await env.DB.prepare(
      'SELECT "providerId" AS id FROM account WHERE "userId" = ? ORDER BY "createdAt" LIMIT 1',
    )
      .bind(user)
      .first<{ id: string }>()
  )?.id ?? "";

/** What a device calls itself, "" for what can't be a name. */
const labelOf = (name: unknown) => {
  const label = typeof name === "string" ? name.trim() : "";
  return label.length > 64 || /\p{C}/u.test(label) ? "" : label;
};

/** The device flow, RFC 8628. The full session Better Auth would hand out never leaves this Worker. */
async function deviceFlow(request: Request, env: Env, path: string) {
  const auth = authFor(env);
  if (path === "/v1/device/code") {
    await limit(env, `code ${addressOf(request)}`, 10, 60);
    await env.DB.prepare('DELETE FROM "deviceCode" WHERE "expiresAt" < ?')
      .bind(new Date().toISOString())
      .run();
    const made = await auth.api.deviceCode({ body: { client_id: CLIENT_ID } });
    return Response.json({ ...made, service_key: await serviceKey(env, made.device_code) });
  }

  await limit(env, `poll ${addressOf(request)}`, 60, 60);
  const { device_code, name, public_key, proof } = await body(request);
  // Checked before the code is spent.
  const label = labelOf(name);
  if (typeof device_code !== "string" || !label) return refuse(400, "invalid_request");
  if (typeof public_key !== "string" || !KEY.test(public_key))
    return refuse(400, "invalid_public_key");
  const at = new URL(request.url).origin;
  if (typeof proof !== "string" || !(await holds(env, at, device_code, public_key, proof)))
    return refuse(400, "invalid_proof");

  const { access_token } = await auth.api.deviceToken({
    body: {
      grant_type: "urn:ietf:params:oauth:grant-type:device_code",
      device_code,
      client_id: CLIENT_ID,
    },
  });
  const { internalAdapter } = await auth.$context;
  const found = await internalAdapter.findSession(access_token);
  await internalAdapter.deleteSession(access_token);
  if (!found) return refuse(500, "server_error");

  const id = random(16);
  const credential = CREDENTIAL + random(32);
  const made = await env.DB.prepare(
    `INSERT INTO device (id, "userId", name, "publicKey", "credentialHash", "createdAt")
     SELECT ?1, ?2, ?3, ?4, ?5, ?6 WHERE (SELECT COUNT(*) FROM device WHERE "userId" = ?2) < ?7`,
  )
    .bind(id, found.user.id, label, public_key, await hashOf(credential), Date.now(), DEVICES)
    .run();
  if (!made.meta.changes) return refuse(409, "too_many_devices");
  // The device shows whose account it joined, so that a person notices a wrong one.
  return Response.json({
    device_id: id,
    credential,
    account: { id: found.user.id, email: found.user.email },
  });
}

async function route(request: Request, env: Env, path: string): Promise<Response> {
  const method = request.method;
  if (method === "POST" && (path === "/v1/device/code" || path === "/v1/device/token"))
    return deviceFlow(request, env, path);

  await limit(env, `api ${addressOf(request)}`, 300, 60);
  const who = await caller(request, env, path);
  const [, , kind, id, action] = path.split("/");

  if (kind === "devices" && !action) {
    if (method === "GET" && !id)
      return Response.json({ devices: await listDevices(env, who.user), self: who.device });
    if (method === "DELETE" && id) {
      // A device may remove itself (signing out). Removing another takes the person.
      if (who.device && who.device !== id) return refuse(403, "forbidden");
      // With the sessions it hosts: a page that knows one hears that it is over, and looks where the computer is now.
      const [, gone] = await env.DB.batch([
        env.DB.prepare('DELETE FROM "relaySession" WHERE "hostDevice" = ? AND "userId" = ?').bind(
          id,
          who.user,
        ),
        env.DB.prepare('DELETE FROM device WHERE id = ? AND "userId" = ?').bind(id, who.user),
      ]);
      if (!gone!.meta.changes) return refuse(404, "not_found");
      return Response.json({ removed: id });
    }
  }

  // The page is of another origin than Better Auth's own routes answer. The cookie goes with the sign-in.
  if (path === "/v1/sign-out") {
    if (method !== "POST" || !who.signIn) return refuse(404, "not_found");
    return authFor(env).api.signOut({ headers: request.headers, asResponse: true });
  }
  if (kind !== "sessions" && path !== "/v1/computers") return refuse(404, "not_found");
  if (kind === "computers") {
    if (method !== "GET") return refuse(404, "not_found");
    return Response.json({ computers: await listComputers(env, who.user) });
  }
  // What follows makes tokens, or serves them: a device's own credential, or the page's sign-in for a join. The page keeps
  // no credential a script can read: its sign-in's cookie asks, and the token it gets is a client's and short. Its id at
  // the relay is its sign-in's, so it stays over a reload.
  const joins = method === "POST" && action === "join";
  const page = joins && who.signIn ? `web-${who.signIn}` : undefined;
  const device = page ?? who.device ?? refuse(403, "device_only");
  await limit(env, `device ${device}`, 120, 60);

  if (!id) {
    if (method === "POST") {
      // Each has its bytes of the day at the relay: one that was removed doesn't make room for another at once.
      await limit(env, `sessions ${who.user}`, SESSIONS, 86_400);
      const session = random(16);
      const made = await env.DB.prepare(
        `INSERT INTO "relaySession" (id, "userId", "createdAt", "hostDevice")
         SELECT ?1, ?2, ?3, ?5 WHERE (SELECT COUNT(*) FROM "relaySession" WHERE "userId" = ?2) < ?4`,
      )
        .bind(session, who.user, Date.now(), SESSIONS, device)
        .run();
      if (!made.meta.changes) return refuse(409, "too_many_sessions");
      return Response.json({ id: session }, { status: 201 });
    }
    if (method === "GET") {
      const { results } = await env.DB.prepare(
        'SELECT id, epoch, "hostDevice" AS host, "createdAt" FROM "relaySession" WHERE "userId" = ? ORDER BY "createdAt", id',
      )
        .bind(who.user)
        .all();
      return Response.json({ sessions: results });
    }
    return refuse(404, "not_found");
  }

  if (!action && method === "DELETE") {
    const gone = await env.DB.prepare(
      'DELETE FROM "relaySession" WHERE id = ? AND "userId" = ? AND "hostDevice" = ?',
    )
      .bind(id, who.user, device)
      .run();
    if (!gone.meta.changes) return refuse(404, "not_found");
    return Response.json({ removed: id });
  }
  if (method !== "POST") return refuse(404, "not_found");

  // Every statement below names the account: a session of another one does not exist.
  const claims = { sub: who.user, dev: device, sid: id };
  if (action === "lease") {
    const label = labelOf((await body(request)).name);
    // Only the device that made it: another of the same person can't put it out. One statement, so two of its hubs never get the same
    // number, and a device removed this moment gets none.
    const leased = await env.DB.prepare(
      `UPDATE "relaySession" SET epoch = epoch + 1
       WHERE id = ?2 AND "hostDevice" = ?1 AND "userId" = ?3 AND EXISTS (SELECT 1 FROM device WHERE id = ?1 AND "userId" = ?3)
       RETURNING epoch`,
    )
      .bind(device, id, who.user)
      .first<{ epoch: number }>();
    if (!leased) return refuse(404, "not_found");
    // The name it signed in with may be an old one, or none of its own: the others see the one it has now.
    if (label)
      await env.DB.prepare(
        'UPDATE device SET name = ?1 WHERE id = ?2 AND "userId" = ?3 AND name <> ?1',
      )
        .bind(label, device, who.user)
        .run();
    const signed = await relayToken(env, { ...claims, role: "host", epoch: leased.epoch });
    return Response.json({
      epoch: leased.epoch,
      ...signed,
      grants: await grantsOf(env, id),
      // The computer shows it beside the email, which can be the same at both.
      provider: await providerOf(env, who.user),
    });
  }
  if (action !== "join" && action !== "renew") return refuse(404, "not_found");
  const session = await env.DB.prepare(
    'SELECT epoch, "hostDevice" AS host FROM "relaySession" WHERE id = ? AND "userId" = ?',
  )
    .bind(id, who.user)
    .first<{ epoch: number; host: string | null }>();
  if (!session) return refuse(404, "not_found");
  if (action === "join") {
    // Whoever is signed in gets in: the client names its key, and the computer hears that it is the person's.
    const { public_key } = await body(request);
    if (typeof public_key !== "string" || !KEY.test(public_key))
      return refuse(400, "invalid_public_key");
    // A computer joins another one, and only as itself: by the key it signed in with.
    if (!page) {
      if (session.host === device) return refuse(403, "own_session");
      const own = await env.DB.prepare(
        'SELECT 1 FROM device WHERE id = ? AND "userId" = ? AND "publicKey" = ?',
      )
        .bind(device, who.user, public_key)
        .first();
      if (!own) return refuse(403, "not_your_key");
    }
    const joined = await relayToken(env, { ...claims, role: "client" });
    return Response.json({ ...joined, grant: await grant(env, id, device, public_key) });
  }
  // A fresh token for the lease it holds: no new number, so clients see no new host.
  const { epoch } = await body(request);
  if (session.host !== device || session.epoch !== epoch) return refuse(409, "stale_lease");
  const signed = await relayToken(env, { ...claims, role: "host", epoch: session.epoch });
  return Response.json({ epoch: session.epoch, ...signed, grants: await grantsOf(env, id) });
}

export async function api(request: Request, env: Env, path: string): Promise<Response> {
  try {
    return await route(request, env, path);
  } catch (error) {
    // Better Auth's answers to a poll: authorization_pending, slow_down, access_denied, expired_token, invalid_grant.
    if (error instanceof APIError) {
      const code = (error.body as { error?: string } | undefined)?.error ?? "bad_request";
      return Response.json({ error: code }, { status: error.statusCode });
    }
    throw error;
  }
}
