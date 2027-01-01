import { PROTOCOL, TOKEN_PREFIX } from "./limits";
import { ID, verify } from "./token";

export { Session } from "./session";

export interface Env {
  SESSIONS: DurableObjectNamespace;
  /** By account, at Cloudflare itself (cloudflare.config.ts). */
  DIALS: RateLimit;
  KEYS: string;
  CONNECTION_MESSAGES_PER_SECOND: string;
  CONNECTION_BYTES_PER_SECOND: string;
  SESSION_MESSAGES_PER_SECOND: string;
  SESSION_BYTES_PER_SECOND: string;
  SESSION_BYTES_PER_DAY: string;
  QUEUE_SECONDS: string;
  HOST_SILENCE_SECONDS: string;
}

const refuse = (status: number, error: string) => Response.json({ error }, { status });

/** Checks the token before the session's object is touched. */
export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    const session = /^\/v1\/session\/([^/]+)$/.exec(new URL(request.url).pathname)?.[1];
    if (!session || !ID.test(session)) return refuse(404, "not_found");
    if (request.headers.get("Upgrade")?.toLowerCase() !== "websocket")
      return refuse(426, "websocket_only");

    const offered = (request.headers.get("Sec-WebSocket-Protocol") ?? "")
      .split(",")
      .map((p) => p.trim());
    const token = offered.find((p) => p.startsWith(TOKEN_PREFIX))?.slice(TOKEN_PREFIX.length);
    if (!offered.includes(PROTOCOL) || !token) return refuse(401, "no_token");
    const claims = await verify(token, env.KEYS);
    if (typeof claims === "string") return refuse(401, claims);
    if (claims.sid !== session) return refuse(403, "wrong_session");
    if (!(await env.DIALS.limit({ key: claims.sub })).success) return refuse(429, "too_many");

    // Only what was verified goes on: no token and no address reaches the object.
    return env.SESSIONS.get(env.SESSIONS.idFromName(session)).fetch("https://session/", {
      headers: { Upgrade: "websocket", "x-claims": JSON.stringify(claims) },
    });
  },
};
