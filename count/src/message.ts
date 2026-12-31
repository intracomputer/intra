/** What Intra sends once a day at most. Nothing else is read, whatever else a body holds. */
export interface Message {
  number: string;
  version: string;
  macos: string;
  chip: string;
  browser: boolean;
  agent: boolean;
}

export const MOST_BYTES = 512;

const TEXTS = {
  number: /^[0-9a-f]{32}$/,
  version: /^\d{1,3}\.\d{1,3}\.\d{1,3}$/,
  macos: /^\d{2}\.\d{1,2}$/,
  chip: /^(M\d{1,2}|other)$/,
} as const;

/** The message in `text`, or nothing when a field is missing, is not of its kind, or says that nothing was used. */
export function read(text: string): Message | undefined {
  let body: unknown;
  try {
    body = JSON.parse(text);
  } catch {
    return undefined;
  }
  if (typeof body !== "object" || body === null) return undefined;
  const all = body as Record<string, unknown>;
  for (const [name, shape] of Object.entries(TEXTS)) {
    const value = all[name];
    if (typeof value !== "string" || !shape.test(value)) return undefined;
  }
  const { number, version, macos, chip, browser, agent } = all as unknown as Message;
  if (typeof browser !== "boolean" || typeof agent !== "boolean" || !(browser || agent))
    return undefined;
  return { number, version, macos, chip, browser, agent };
}
