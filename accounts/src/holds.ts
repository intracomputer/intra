/**
 * That a device holds the private half of the key it names. A key is no secret: without this, who is signed in to an account could
 * list another device under a computer's own key. The service has a key for each device code, made from its secret, so nothing is kept.
 */
import type { Env } from "./env";

const X25519 = { name: "X25519" };
const HMAC = { name: "HMAC", hash: "SHA-256" };
const said = (what: string, code: string) =>
  new TextEncoder().encode(`intra.accounts.v1 ${what} ${code}`);
/** A PKCS#8 header: what follows it is an X25519 private key. */
const PRIVATE = [48, 46, 2, 1, 0, 48, 5, 6, 3, 43, 101, 110, 4, 34, 4, 32];

async function keyFor(env: Env, code: string) {
  const secret = await crypto.subtle.importKey(
    "raw",
    new TextEncoder().encode(env.BETTER_AUTH_SECRET),
    HMAC,
    false,
    ["sign"],
  );
  const own = new Uint8Array(await crypto.subtle.sign("HMAC", secret, said("service key", code)));
  return crypto.subtle.importKey("pkcs8", new Uint8Array([...PRIVATE, ...own]), X25519, true, [
    "deriveBits",
  ]);
}

/** The public half of the service's key for this code. */
export const serviceKey = async (env: Env, code: string) =>
  ((await crypto.subtle.exportKey("jwk", await keyFor(env, code))) as JsonWebKey).x!;

const bytesOf = (text: string) =>
  Uint8Array.from(atob(text.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));

/**
 * `proof`: HMAC-SHA-256 with what X25519 makes of the two keys, over "intra.accounts.v1 device", the address the device knows this service
 * by, and the code. By the address, another service can't pass on here what a device says to it.
 */
export async function holds(
  env: Env,
  at: string,
  code: string,
  key: string,
  proof: string,
): Promise<boolean> {
  try {
    const theirs = await crypto.subtle.importKey("raw", bytesOf(key), X25519, false, []);
    const shared = await crypto.subtle.deriveBits(
      { ...X25519, public: theirs },
      await keyFor(env, code),
      256,
    );
    if (new Uint8Array(shared).every((it) => it === 0)) return false;
    const by = await crypto.subtle.importKey("raw", shared, HMAC, false, ["verify"]);
    return await crypto.subtle.verify("HMAC", by, bytesOf(proof), said(`device ${at}`, code));
  } catch {
    // A key that agrees with none.
    return false;
  }
}
