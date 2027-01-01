/** The token every connection brings: a JWT signed with Ed25519. */
export interface Claims {
  sub: string; // account id
  dev: string; // device id
  role: "host" | "client";
  sid: string; // session id
  iat: number;
  exp: number;
  epoch: number; // the host's lease number; 0 for a client
}

export const ID = /^[A-Za-z0-9_-]{1,64}$/;
const LONGEST_SECONDS = 15 * 60;
const CLOCK_SKEW_SECONDS = 60;

const imported = new Map<string, Promise<CryptoKey>>();

function bytes(base64url: string): Uint8Array<ArrayBuffer> {
  const text = atob(base64url.replace(/-/g, "+").replace(/_/g, "/"));
  return Uint8Array.from(text, (c) => c.charCodeAt(0));
}

function json(part: string): Record<string, unknown> {
  return JSON.parse(new TextDecoder().decode(bytes(part)));
}

const whole = (n: unknown): n is number => Number.isSafeInteger(n) && (n as number) >= 0;

/** The claims of a good token, or why it is refused. `keys` is the KEYS variable. */
export async function verify(token: string, keys: string): Promise<Claims | "bad_token" | "expired"> {
  try {
    const [head = "", body = "", signature = "", more] = token.split(".");
    const { alg, kid } = json(head);
    const all: Record<string, string> = JSON.parse(keys);
    if (more !== undefined || alg !== "EdDSA" || typeof kid !== "string" || !Object.hasOwn(all, kid)) return "bad_token";
    const x = all[kid]!;
    let key = imported.get(x);
    if (!key) {
      key = crypto.subtle.importKey("raw", bytes(x), { name: "Ed25519" }, false, ["verify"]);
      imported.set(x, key);
    }
    const signed = new TextEncoder().encode(`${head}.${body}`);
    if (!(await crypto.subtle.verify({ name: "Ed25519" }, await key, bytes(signature), signed))) return "bad_token";

    const { sub, dev, role, sid, iat, exp, epoch } = json(body);
    for (const id of [sub, dev, sid]) if (typeof id !== "string" || !ID.test(id)) return "bad_token";
    if (role !== "host" && role !== "client") return "bad_token";
    if (role === "host" && !whole(epoch)) return "bad_token";
    const now = Date.now() / 1000;
    if (!whole(iat) || !whole(exp) || exp - iat > LONGEST_SECONDS || iat > now + CLOCK_SKEW_SECONDS) return "bad_token";
    if (exp <= now) return "expired";
    return { sub, dev, role, sid, iat, exp, epoch: role === "host" ? (epoch as number) : 0 } as Claims;
  } catch {
    return "bad_token";
  }
}
