import type { Env } from "./env";

/**
 * One counter per key in a fixed window, taken and checked in one statement. The key is hashed with the secret:
 * it holds an address or an id, and neither is kept. A try past the limit writes nothing.
 */
export async function take(env: Env, key: string, max: number, seconds: number) {
  const hmac = await crypto.subtle.importKey(
    "raw",
    new TextEncoder().encode(env.BETTER_AUTH_SECRET),
    { name: "HMAC", hash: "SHA-256" },
    false,
    ["sign"],
  );
  const hashed = hex(await crypto.subtle.sign("HMAC", hmac, new TextEncoder().encode(key)));
  const now = Date.now();
  const row = await env.DB.prepare(
    `INSERT INTO rate (key, count, resets) VALUES (?1, 1, ?2)
     ON CONFLICT (key) DO UPDATE SET
       count = CASE WHEN resets <= ?3 THEN 1 ELSE count + 1 END,
       resets = CASE WHEN resets <= ?3 THEN ?2 ELSE resets END
     WHERE count < ?4 OR resets <= ?3
     RETURNING count, resets`,
  )
    .bind(hashed, now + seconds * 1000, now, max)
    .first<{ count: number; resets: number }>();
  if (!row) {
    const full = await env.DB.prepare("SELECT resets FROM rate WHERE key = ?")
      .bind(hashed)
      .first<{ resets: number }>();
    const left = full ? full.resets - now : 0;
    return { allowed: false, retryAfter: Math.max(1, Math.ceil(left / 1000)) };
  }
  // A new window is a good time to drop the ones that are over.
  if (row.count === 1) await env.DB.prepare("DELETE FROM rate WHERE resets <= ?").bind(now).run();
  return { allowed: true, retryAfter: 0 };
}

export const hex = (bytes: ArrayBuffer) =>
  Array.from(new Uint8Array(bytes), (b) => b.toString(16).padStart(2, "0")).join("");
