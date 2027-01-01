import { api, isOfPage } from "./api";
import { authFor } from "./auth";
import type { Env } from "./env";
import { addressOf, body, Refusal, refuse } from "./http";
import { isBack, page } from "./pages";

/** What of Better Auth is reachable, and of a POST the fields that go on to it. Everything else it can do is not here. */
const AUTH: Record<string, "GET" | string[]> = {
  "sign-in/social": ["provider", "callbackURL"],
  "callback/github": "GET",
  "callback/google": "GET",
  "sign-out": [],
  "revoke-sessions": [],
  "passkey/generate-register-options": "GET",
  "passkey/verify-registration": ["response"],
  "passkey/generate-authenticate-options": "GET",
  "passkey/verify-authentication": ["response"],
  "passkey/delete-passkey": ["id"],
  "device/approve": ["userCode"],
  "device/deny": ["userCode"],
};

/** A passkey's answer has certificates in it. */
const AUTH_BYTES = 16_384;
const PASSKEYS = 20;

async function hasRoom(request: Request, env: Env) {
  const session = await authFor(env).api.getSession({ headers: request.headers });
  if (!session) return refuse(401, "unauthorized");
  const { n } = (await env.DB.prepare('SELECT COUNT(*) AS n FROM passkey WHERE "userId" = ?')
    .bind(session.user.id)
    .first<{ n: number }>())!;
  if (n >= PASSKEYS) refuse(409, "too_many_passkeys");
}

async function auth(request: Request, env: Env, path: string) {
  const fields = Object.hasOwn(AUTH, path) ? AUTH[path]! : refuse(404, "not_found");
  if (request.method !== (fields === "GET" ? "GET" : "POST")) refuse(404, "not_found");
  const url = new URL(request.url);
  // Only what a provider sends back is asked with something behind the path.
  if (!path.startsWith("callback/")) url.search = "";
  if (fields === "GET") return authFor(env).handler(new Request(url, request));

  if (path === "passkey/verify-registration") await hasRoom(request, env);
  // Only these go on: a caller can't ask a provider for more, bring a token of its own, or have us keep a name of any length.
  const said = await body(request, AUTH_BYTES);
  const passed = Object.fromEntries(fields.map((field) => [field, said[field]]));
  // One that failed comes back to where it was begun, so that the next try leads there too.
  if (path === "sign-in/social") {
    // Our own pages by name: Better Auth takes more for a path of ours than is one ("/.//evil.test").
    if (!isBack(passed.callbackURL)) refuse(403, "bad_callback");
    passed.errorCallbackURL = passed.callbackURL;
  }
  const headers = new Headers(request.headers);
  headers.delete("content-length");
  headers.set("content-type", "application/json");
  return authFor(env).handler(
    new Request(url, { method: "POST", headers, body: JSON.stringify(passed) }),
  );
}

const headers = (env: Env) => ({
  "Content-Security-Policy": `default-src 'none'; script-src 'self'; style-src 'self'; font-src ${env.WEB_URL}; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'`,
  "Referrer-Policy": "no-referrer",
  "Cross-Origin-Opener-Policy": "same-origin",
  "X-Content-Type-Options": "nosniff",
  "Strict-Transport-Security": "max-age=63072000; includeSubDomains",
});

async function answer(request: Request, env: Env): Promise<Response> {
  const { pathname } = new URL(request.url);
  authFor(env); // Refuses a bad configuration before anything is answered.
  // Ahead of every count of ours, which is a write: a flood from one address costs none.
  const { success } = await env.FLOOD.limit({ key: addressOf(request) });
  if (!success) throw new Refusal(429, "too_many", 60);
  if (pathname.startsWith("/api/auth/"))
    return auth(request, env, pathname.slice("/api/auth/".length));
  if (pathname.startsWith("/v1/")) return api(request, env, pathname);
  if (request.method === "GET") return page(request, env, pathname);
  return refuse(404, "not_found");
}

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    let response: Response;
    try {
      response = await answer(request, env);
    } catch (error) {
      // Nothing is logged: an error here may hold a token or an email.
      if (error instanceof Refusal) {
        const headers = error.retryAfter ? { "Retry-After": String(error.retryAfter) } : undefined;
        response = Response.json({ error: error.error }, { status: error.status, headers });
      } else response = Response.json({ error: "server_error" }, { status: 500 });
    }
    const secured = new Response(response.body, response);
    // The phone's page reads these answers, and why one was refused, from an origin of its own.
    if (request.headers.get("Origin") === env.WEB_URL && isOfPage(new URL(request.url).pathname)) {
      secured.headers.set("Access-Control-Allow-Origin", env.WEB_URL);
      secured.headers.set("Access-Control-Allow-Credentials", "true");
    }
    for (const [name, value] of Object.entries(headers(env))) secured.headers.set(name, value);
    if (!secured.headers.has("Cache-Control"))
      secured.headers.set("Cache-Control", "no-store, no-transform");
    return secured;
  },
};
