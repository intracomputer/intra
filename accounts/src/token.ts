import type { Env } from "./env";

/** The relay takes no token that lives longer: relay/README.md. */
export const TOKEN_SECONDS = 15 * 60;

export interface Claims {
  sub: string;
  dev: string;
  role: "host" | "client";
  sid: string;
  epoch?: number;
}

let imported: { from: string; kid: string; key: CryptoKey } | undefined;

const base64url = (data: ArrayBuffer | string) =>
  btoa(typeof data === "string" ? data : String.fromCharCode(...new Uint8Array(data)))
    .replace(/\+/g, "-")
    .replace(/\//g, "_")
    .replace(/=+$/, "");

/** A JWT signed with Ed25519, as the relay reads it. Ids are ASCII, so btoa is enough. */
export async function relayToken(env: Env, claims: Claims) {
  if (imported?.from !== env.RELAY_KEY) {
    const { kid, kty, crv, x, d } = JSON.parse(env.RELAY_KEY);
    const key = await crypto.subtle.importKey(
      "jwk",
      { kty, crv, x, d },
      { name: "Ed25519" },
      false,
      ["sign"],
    );
    imported = { from: env.RELAY_KEY, kid, key };
  }
  const iat = Math.floor(Date.now() / 1000);
  const exp = iat + TOKEN_SECONDS;
  const head = base64url(JSON.stringify({ alg: "EdDSA", typ: "JWT", kid: imported.kid }));
  const signed = `${head}.${base64url(JSON.stringify({ ...claims, iat, exp }))}`;
  const signature = await crypto.subtle.sign(
    "Ed25519",
    imported.key,
    new TextEncoder().encode(signed),
  );
  return { token: `${signed}.${base64url(signature)}`, exp };
}
