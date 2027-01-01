export interface Env {
  DB: D1Database;
  BASE_URL: string;
  /** The page a phone opens (web/): the one other origin that may ask for a token with a person's cookie. */
  WEB_URL: string;
  /** By address, at Cloudflare itself (cloudflare.config.ts). */
  FLOOD: RateLimit;
  DEVICE_CODE_SECONDS: string;
  DEVICE_POLL_SECONDS: string;
  // Secrets.
  BETTER_AUTH_SECRET: string;
  // A provider with no id is not offered.
  GITHUB_CLIENT_ID?: string;
  GITHUB_CLIENT_SECRET?: string;
  GOOGLE_CLIENT_ID?: string;
  GOOGLE_CLIENT_SECRET?: string;
  /** The private Ed25519 key that signs relay tokens: a JWK with its `kid`. */
  RELAY_KEY: string;
}
