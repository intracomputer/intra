// The Worker running here (Miniflare with a local D1), and made-up people who use Intra.
import { createHash, randomBytes } from "node:crypto";
import { readdirSync, readFileSync } from "node:fs";
import { Miniflare } from "miniflare";
import settings from "../cloudflare.config.ts";

export const BASE = "https://count.test";
export const today = () => Math.floor(Date.now() / 86_400_000);
export const aNumber = () => randomBytes(16).toString("hex");

export async function count({ port, limit = 20, owner = true } = {}) {
  const key = randomBytes(32).toString("base64url");
  const bundle = "../.cloudflare/output/v1/workers/default/bundle/index.js";
  const mf = new Miniflare({
    cf: false,
    ...(port ? { host: "127.0.0.1", port } : {}),
    workers: [
      {
        config: {
          name: "count",
          compatibilityDate: settings.worker.compatibilityDate,
          manifest: {
            mainModule: "index.js",
            modules: {
              "index.js": {
                type: "esm",
                contents: readFileSync(new URL(bundle, import.meta.url), "utf8"),
              },
            },
          },
          env: {
            DB: { type: "d1", id: "count" },
            LIMIT: { type: "rate-limit", namespace: "1", simple: { limit, period: 60 } },
            ...(owner
              ? {
                  OWNER_KEY_HASH: {
                    type: "text",
                    value: createHash("sha256").update(key).digest("hex"),
                  },
                }
              : {}),
          },
        },
      },
    ],
  });
  await mf.ready;
  const db = await mf.getD1Database("DB", "count");
  const migrations = new URL("../migrations/", import.meta.url);
  for (const file of readdirSync(migrations).sort()) {
    const sql = readFileSync(new URL(file, migrations), "utf8").replace(/^--.*$/gm, "");
    const all = sql.split(";").map((s) => s.trim());
    await db.batch(all.filter(Boolean).map((s) => db.prepare(s)));
  }
  let addresses = 1;
  return {
    db,
    key,
    fetch: (path, options) => mf.dispatchFetch(BASE + path, options),
    /** One message, from an address of its own unless told. */
    send: (body, address = `10.0.0.${addresses++}`) =>
      mf.dispatchFetch(`${BASE}/v1/day`, {
        method: "POST",
        headers: { "cf-connecting-ip": address },
        body: typeof body === "string" ? body : JSON.stringify(body),
      }),
    rows: async (table = "used") => (await db.prepare(`SELECT * FROM ${table}`).all()).results,
    /** Rows as [number, days ago, fields]. */
    seed: async (rows) => {
      const all = rows.map(([number, ago, f = {}]) => [
        number,
        today() - ago,
        f.version ?? "0.1.5",
        f.macos ?? "27.0",
        f.chip ?? "M3",
        +(f.browser ?? true),
        +(f.agent ?? false),
      ]);
      const fields = [0, 1, 2, 3, 4, 5, 6].map((i) => `value ->> ${i}`).join(", ");
      const sql = `INSERT INTO used SELECT ${fields} FROM json_each(?)`;
      for (let i = 0; i < all.length; i += 2000)
        await db
          .prepare(sql)
          .bind(JSON.stringify(all.slice(i, i + 2000)))
          .run();
    },
    night: async () => (await mf.getWorker("count")).scheduled({ cron: "10 0 * * *" }),
    stop: () => mf.dispose(),
  };
}
