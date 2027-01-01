/**
 * What this service says of a phone to the computer it wants to reach: that whoever is signed in to the computer's account holds this key.
 * It says so with a secret that only the computer gets, with its lease, so the relay in between can say nothing of the kind. Nothing is kept:
 * the secret is made from the service's own, for one session. hub/blood/trust/line_grant.blood reads it.
 */
import type { Env } from "./env";

/** As long as a page needs from its answer to the end of the handshake, on a slow network and by clocks that differ. */
const GRANT_SECONDS = 10 * 60;
const HMAC = { name: "HMAC", hash: "SHA-256" };
const text = (it: string) => new TextEncoder().encode(it);
const base64url = (bytes: Uint8Array) =>
  btoa(String.fromCharCode(...bytes))
    .replace(/\+/g, "-")
    .replace(/\//g, "_")
    .replace(/=+$/, "");

async function mac(key: Uint8Array<ArrayBuffer>, what: string) {
  const by = await crypto.subtle.importKey("raw", key, HMAC, false, ["sign"]);
  return new Uint8Array(await crypto.subtle.sign("HMAC", by, text(what)));
}

const secretOf = (env: Env, session: string) =>
  mac(text(env.BETTER_AUTH_SECRET), `intra.accounts.v1 grants ${session}`);

/** For the session's own host, and nobody else. */
export const grantsOf = async (env: Env, session: string) =>
  base64url(await secretOf(env, session));

/** `device`: the sign-in, as the relay names it. The proof, then the second it ends at. */
export async function grant(env: Env, session: string, device: string, key: string) {
  const until = Math.floor(Date.now() / 1000) + GRANT_SECONDS;
  const out = new Uint8Array(40);
  const secret = await secretOf(env, session);
  out.set(await mac(secret, `intra.accounts.v1 grant ${device} ${key} ${until}`));
  new DataView(out.buffer).setBigUint64(32, BigInt(until));
  return base64url(out);
}
