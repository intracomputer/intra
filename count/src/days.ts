import type { Env } from "./env";
import type { Message } from "./message";

/** How long a row with a number is kept. */
const KEPT_DAYS = 90;

export const today = () => Math.floor(Date.now() / 86_400_000);

/** A second message on the same day changes that day's row. */
export async function add(env: Env, m: Message) {
  await env.DB.prepare(
    `INSERT INTO used (number, day, version, macos, chip, browser, agent) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)
     ON CONFLICT (number, day) DO UPDATE SET version = ?3, macos = ?4, chip = ?5,
       browser = max(browser, ?6), agent = max(agent, ?7)`,
  )
    .bind(m.number, today(), m.version, m.macos, m.chip, +m.browser, +m.agent)
    .run();
}

/** Writes the totals of every day that is over and has none, then drops the rows that are too old. */
export async function close(env: Env) {
  const now = today();
  const open = await env.DB.prepare(
    "SELECT DISTINCT day FROM used WHERE day < ? AND day NOT IN (SELECT day FROM total)",
  )
    .bind(now)
    .all<{ day: number }>();
  for (const { day } of open.results)
    await env.DB.batch(
      Object.entries(TOTALS).map(([what, sql]) =>
        env.DB.prepare(`INSERT OR REPLACE INTO total (day, what, count) ${sql}`).bind(day, what),
      ),
    );
  await env.DB.prepare("DELETE FROM used WHERE day <= ?")
    .bind(now - KEPT_DAYS)
    .run();
}

/** ?1 is the day, ?2 the name it is kept under. */
const TOTALS = {
  browser:
    "SELECT ?1 AS day, ?2 AS what, count(*) AS count FROM used WHERE day = ?1 AND browser AND NOT agent",
  agents:
    "SELECT ?1 AS day, ?2 AS what, count(*) AS count FROM used WHERE day = ?1 AND agent AND NOT browser",
  both: "SELECT ?1 AS day, ?2 AS what, count(*) AS count FROM used WHERE day = ?1 AND browser AND agent",
  week: "SELECT ?1 AS day, ?2 AS what, count(DISTINCT number) AS count FROM used WHERE day BETWEEN ?1 - 6 AND ?1",
  month:
    "SELECT ?1 AS day, ?2 AS what, count(DISTINCT number) AS count FROM used WHERE day BETWEEN ?1 - 29 AND ?1",
};

export interface Numbers {
  today: number;
  /** Newest first; `week` and `month` are the 7 and 30 days that end there. */
  days: {
    day: number;
    browser: number;
    agents: number;
    both: number;
    week: number;
    month: number;
  }[];
  /** First seen 7 to 36 days ago, and those of them seen again 7 days later or more. */
  came: { of: number; back: number };
  versions: Share[];
  macos: Share[];
  chips: Share[];
}
type Share = { name: string; count: number };

export async function numbers(env: Env): Promise<Numbers> {
  await close(env);
  const now = today();
  // Of the last 7 days, each number as it was last.
  const share = (field: "version" | "macos" | "chip") =>
    env.DB.prepare(
      `SELECT ${field} AS name, count(*) AS count FROM used AS u
       WHERE day > ?1 - 7 AND day = (SELECT max(day) FROM used WHERE number = u.number)
       GROUP BY ${field} ORDER BY count DESC, name DESC LIMIT 8`,
    ).bind(now);
  const [came, versions, macos, chips, kept, ...live] = await env.DB.batch([
    env.DB.prepare(
      `SELECT count(*) AS "of", coalesce(sum(last >= first + 7), 0) AS back
       FROM (SELECT min(day) AS first, max(day) AS last FROM used GROUP BY number)
       WHERE first BETWEEN ?1 - 36 AND ?1 - 7`,
    ).bind(now),
    share("version"),
    share("macos"),
    share("chip"),
    env.DB.prepare("SELECT day, what, count FROM total"),
    ...Object.entries(TOTALS).map(([what, sql]) => env.DB.prepare(sql).bind(now, what)),
  ]);
  const days = new Map<number, Numbers["days"][number]>();
  for (const row of [kept!, ...live].flatMap((r) => r.results) as {
    day: number;
    what: string;
    count: number;
  }[]) {
    const day = days.get(row.day) ?? {
      day: row.day,
      browser: 0,
      agents: 0,
      both: 0,
      week: 0,
      month: 0,
    };
    days.set(row.day, { ...day, [row.what]: row.count });
  }
  return {
    today: now,
    days: [...days.values()].sort((a, b) => b.day - a.day),
    came: came!.results[0] as Numbers["came"],
    versions: versions!.results as Share[],
    macos: macos!.results as Share[],
    chips: chips!.results as Share[],
  };
}
