import { getIP } from "@better-auth/core/utils/ip";
import { IP } from "./auth";
import type { Env } from "./env";
import { take } from "./limit";

export class Refusal extends Error {
  constructor(
    readonly status: number,
    readonly error: string,
    readonly retryAfter?: number,
  ) {
    super(error);
  }
}

export const refuse = (status: number, error: string): never => {
  throw new Refusal(status, error);
};

export const addressOf = (request: Request) =>
  getIP(request, { advanced: { ipAddress: IP } }) ?? "none";

export async function limit(env: Env, key: string, max: number, seconds: number) {
  const { allowed, retryAfter } = await take(env, key, max, seconds);
  if (!allowed) throw new Refusal(429, "too_many", retryAfter);
}

const BODY_BYTES = 4096;

/** Stops at the cap: one sent in pieces does not say how long it is. */
async function firstBytes(request: Request, most: number): Promise<string> {
  if (!request.body) return "";
  const decoder = new TextDecoder();
  let bytes = 0;
  let text = "";
  for await (const piece of request.body) {
    bytes += piece.byteLength;
    if (bytes > most) refuse(413, "too_big");
    text += decoder.decode(piece, { stream: true });
  }
  return text + decoder.decode();
}

export async function body(request: Request, most = BODY_BYTES): Promise<Record<string, unknown>> {
  if (Number(request.headers.get("content-length") ?? 0) > most) refuse(413, "too_big");
  const text = await firstBytes(request, most);
  try {
    const value = JSON.parse(text || "{}");
    if (value && typeof value === "object" && !Array.isArray(value)) return value;
  } catch {}
  return refuse(400, "bad_request");
}
