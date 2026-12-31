export interface Env {
  DB: D1Database;
  LIMIT: RateLimit;
  /** SHA-256 of the key in the owner's link, in hex. A secret; without it nobody opens the page. */
  OWNER_KEY_HASH?: string;
}
