import { add, close, numbers } from "./days";
import type { Env } from "./env";
import { MOST_BYTES, read } from "./message";
import { closed, page } from "./page";

const refuse = (status: number, error: string) => Response.json({ error }, { status });

export default {
  async fetch(request, env): Promise<Response> {
    const { pathname } = new URL(request.url);
    if (pathname === "/v1/day") {
      if (request.method !== "POST") return refuse(405, "post_only");
      const { success } = await env.LIMIT.limit({ key: network(request) });
      if (!success) return refuse(429, "too_many");
      if (Number(request.headers.get("content-length") ?? MOST_BYTES + 1) > MOST_BYTES)
        return refuse(413, "too_large");
      const message = read(await request.text());
      if (!message) return refuse(400, "not_this");
      await add(env, message);
      return new Response(null, { status: 204 });
    }
    if (pathname === "/in" && request.method === "POST") {
      const key = await request.text();
      if (!(await isOwner(env, key))) return refuse(403, "not_yours");
      const cookie = `${COOKIE}=${key}; Path=/; Max-Age=34560000; Secure; HttpOnly; SameSite=Lax`;
      return new Response(null, { status: 204, headers: { "set-cookie": cookie } });
    }
    if (pathname !== "/" || request.method !== "GET") return refuse(404, "not_found");
    return (await isOwner(env, cookieOf(request))) ? page(await numbers(env)) : closed();
  },
  async scheduled(_event, env) {
    await close(env);
  },
} satisfies ExportedHandler<Env>;

/** Who the limit counts: an address, or for IPv6 the network it is in, where one computer has them all. */
function network(request: Request) {
  const address = request.headers.get("cf-connecting-ip") ?? "";
  return address.includes(":") ? address.split(":").slice(0, 4).join(":") : address;
}

const COOKIE = "__Host-owner";

const cookieOf = (request: Request) =>
  (request.headers.get("cookie") ?? "")
    .split("; ")
    .find((c) => c.startsWith(`${COOKIE}=`))
    ?.slice(COOKIE.length + 1) ?? "";

/** The key is 32 random bytes, so its plain hash gives nothing away. */
async function isOwner(env: Env, key: string) {
  if (!env.OWNER_KEY_HASH || !/^[\w-]{43}$/.test(key)) return false;
  const hash = new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(key)));
  return Array.from(hash, (b) => b.toString(16).padStart(2, "0")).join("") === env.OWNER_KEY_HASH;
}
