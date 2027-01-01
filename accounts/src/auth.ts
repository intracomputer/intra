import { passkey } from "@better-auth/passkey";
import { betterAuth } from "better-auth";
import { deviceAuthorization } from "better-auth/plugins/device-authorization";
import type { Env } from "./env";
import { take } from "./limit";

/** How an address is read: Cloudflare writes this header itself, a caller cannot. IPv6 counts by its /64. */
export const IP = { ipAddressHeaders: ["cf-connecting-ip"] };

/** The only client of the device flow. It is no secret. */
export const CLIENT_ID = "intra";

// What the providers give and we have no use for is never written.
const NO_PROVIDER_TOKENS = { accessToken: null, refreshToken: null, idToken: null };

function create(env: Env) {
  // Better Auth refuses its own public default secret only when NODE_ENV says production. Here nothing does.
  if (!env.BETTER_AUTH_SECRET || env.BETTER_AUTH_SECRET.length < 32)
    throw new Error("BETTER_AUTH_SECRET");
  // Cookies are Secure, and passkeys work, only on https.
  if (!/^https:\/\/[^/]+$|^http:\/\/localhost(:\d+)?$/.test(env.BASE_URL))
    throw new Error("BASE_URL");
  // At most `max` tries in `window` seconds, per address and path.
  const tries = (window: number, max: number) => ({ window, max });
  return betterAuth({
    appName: "Intra",
    baseURL: env.BASE_URL,
    secret: env.BETTER_AUTH_SECRET,
    database: env.DB,
    telemetry: { enabled: false },
    // Its messages name emails, origins and codes.
    logger: { disabled: true },
    onAPIError: { errorURL: `${env.BASE_URL}/` },
    socialProviders: {
      github: {
        enabled: !!env.GITHUB_CLIENT_ID,
        clientId: env.GITHUB_CLIENT_ID ?? "",
        clientSecret: env.GITHUB_CLIENT_SECRET,
        disableDefaultScope: true,
        scope: ["user:email"],
        mapProfileToUser: () => ({ image: undefined }),
      },
      google: {
        enabled: !!env.GOOGLE_CLIENT_ID,
        clientId: env.GOOGLE_CLIENT_ID ?? "",
        clientSecret: env.GOOGLE_CLIENT_SECRET,
        disableDefaultScope: true,
        scope: ["openid", "email"],
        includeGrantedScopes: false,
        mapProfileToUser: () => ({ name: "", image: undefined }),
      },
    },
    // The same email at the other provider is the same account: Better Auth's own rule, which asks both sides for a verified one.
    databaseHooks: {
      user: {
        create: {
          // An email nobody has shown to be theirs would keep its owner out, and stand on a computer as if it were theirs.
          before: async (user) => (user.emailVerified ? { data: { ...user, image: null } } : false),
        },
      },
      account: {
        create: { before: async (account) => ({ data: { ...account, ...NO_PROVIDER_TOKENS } }) },
        update: { before: async (account) => ({ data: { ...account, ...NO_PROVIDER_TOKENS } }) },
      },
      session: {
        create: {
          before: async (session) => ({ data: { ...session, ipAddress: "", userAgent: "" } }),
        },
      },
    },
    rateLimit: {
      enabled: true,
      customStorage: { consume: (key, rule) => take(env, key, rule.max, rule.window) },
      customRules: {
        "/device/approve": tries(600, 10),
        "/device/deny": tries(600, 10),
        "/passkey/*": tries(60, 20),
      },
    },
    advanced: {
      ipAddress: IP,
      // Better Auth turns this off by itself in a test environment. Never.
      disableOriginCheck: false,
    },
    plugins: [
      passkey({
        rpName: "Intra",
        rpID: new URL(env.BASE_URL).hostname,
        origin: env.BASE_URL,
        // A passkey is the whole sign-in: it asks for the finger, face or PIN.
        authenticatorSelection: { userVerification: "required", residentKey: "required" },
      }),
      deviceAuthorization({
        expiresIn: `${Number(env.DEVICE_CODE_SECONDS)}s`,
        interval: `${Number(env.DEVICE_POLL_SECONDS)}s`,
        validateClient: (id) => id === CLIENT_ID,
        verificationUri: `${env.BASE_URL}/device`,
      }),
    ],
  });
}

export type Auth = ReturnType<typeof create>;

const made = new WeakMap<Env, Auth>();
export function authFor(env: Env): Auth {
  let auth = made.get(env);
  if (!auth) made.set(env, (auth = create(env)));
  return auth;
}
