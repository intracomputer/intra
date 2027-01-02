# Intra accounts

A person signs in (GitHub, Google or a passkey; no passwords; GitHub and Google with the same verified email are one account), their computers and phones are listed under them, and each gets
the short tokens that open [the relay](../relay/README.md). One Cloudflare Worker, [Better Auth](https://better-auth.com) on D1.
Remote control is free for everyone. It stores who you are, your devices and your sessions' numbers: nothing of the work.

## Routes

**A device** (no browser needed: RFC 8628). JSON in and out; a refusal is `{"error":…}`.

| Route                   | Body → answer                                                                                                          |
| ----------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| `POST /v1/device/code`  | → `device_code`, `user_code`, `verification_uri`, `verification_uri_complete`, `expires_in`, `interval`, `service_key` |
| `POST /v1/device/token` | `device_code`, `name` (≤ 64), `public_key` (X25519, base64url), `proof` → `device_id`, `credential`, `account`         |

`proof` shows that the device holds its key: HMAC-SHA-256, by what X25519 makes of that key and `service_key`, over
`intra.accounts.v1 device `, the address the device knows this service by, a space and the `device_code` (`src/holds.ts`). Poll every `interval` seconds. Until a person approves: `authorization_pending`, `slow_down`; then `access_denied`,
`expired_token`, `invalid_grant` or `invalid_proof`. The credential is shown once; keep it in the system's keychain. Show the account it names.

**With `Authorization: Bearer <credential>`**

| Route                          | Answer                                                                                                                                                                                                                     |
| ------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /v1/devices`              | every device of the account with its `publicKey`; `self`                                                                                                                                                                   |
| `DELETE /v1/devices/<id>`      | a device removes only itself (the person removes any, in the browser)                                                                                                                                                      |
| `POST /v1/sessions`            | a new session's `id` (128 random bits)                                                                                                                                                                                     |
| `GET /v1/sessions`             | `id`, `epoch`, `host` (the device that leased last)                                                                                                                                                                        |
| `DELETE /v1/sessions/<id>`     |                                                                                                                                                                                                                            |
| `POST /v1/sessions/<id>/lease` | `{"name":…}`, what the computer is called now (may be left out) → the next `epoch`, a host's `token`, `exp`, `grants`: the secret by which it knows this service's grants, and `provider`: whose sign-in opens the account |
| `POST /v1/sessions/<id>/renew` | `{"epoch":n}` → the same for the lease this device holds; `stale_lease` if not                                                                                                                                             |

Only the device that made a session leases or removes it. A host leases once, then renews: a lease per refresh would tell every client that the host changed.

**The phone's page** ([`../web`](../web)) is on another origin, `WEB_URL`. It keeps no credential: it sends its person to `/web`
(sign in, then back to `WEB_URL`), and asks `POST /v1/sessions/<id>/join` with that sign-in's cookie, which no script reads.
With its own `{"public_key":"…"}` it gets a client's `token` and `exp` for one of that person's sessions, and a `grant`: by that the computer lets
the key in, with no question ([the line](../relay/LINE.md)). Before that it asks `GET /v1/computers`: `session`, `name`, `key` and `since` of each
device that hosts one. `POST /v1/sign-out` ends the sign-in. Those three are all that `WEB_URL` may ask or read.

**A computer to another computer** ([the line](../relay/LINE.md)): with its own credential it asks the same `GET /v1/computers` and
`POST /v1/sessions/<id>/join`. It joins only a session of its account that another device made, and names only the public key it
signed in with (`not_your_key`, `own_session`). The token's `dev` and the grant name its device id.

**Pages:** `/` (sign in; devices and passkeys), `/web` (sign in for the phone's page), `/device` (approve a code). Under `/api/auth/` only what these pages use answers.

## Removing a device

Its credential and its sessions end at once. Relay tokens it already has run out by themselves, within 15 minutes.

## If this service were taken over

**Whoever holds it, or `BETTER_AUTH_SECRET`, can get in to every computer that has Settings > Account on**, as the person's phone could: it gives the
grants by which a computer lets a phone in. That is the price of signing in and nothing more. The computer says that a phone connected, and its
person can remove it or turn phones off. It could also:

- sign relay tokens for any account: connect to a session, take over as its host, or keep the real one out;
- serve changed pages, and see names, emails and who has which device.

It can't read or change the line of a phone that has pinned its computer: that phone keeps to the key it knows.

## Run

```sh
npm ci --prefix relay && cd accounts && npm ci   # its tests use the relay
npm test          # builds this and the relay, then fake providers and devices against Miniflare; no account, under 30 s
npm run check     # types
npm run dev       # on this machine, with the secrets and BASE_URL=http://localhost:<port> from .dev.vars
```

## Deploy your own

1. Pick the address. In `cloudflare.config.ts`, set it as `BASE_URL` (`https://…`, no slash at the end) and in `domains`.
   Passkeys are bound to its host name: changing it later loses them.
2. `npx cf auth login && npx cf d1 create --name intra-accounts`; put the id in `cloudflare.config.ts` and `package.json`.
3. A GitHub OAuth app with callback `<BASE_URL>/api/auth/callback/github`. A Google OAuth client (web) with redirect
   `<BASE_URL>/api/auth/callback/google` and the scopes `openid email`.
4. A key pair for the relay. The first line goes in the relay's `KEYS` (public), the second is the secret `RELAY_KEY`:

   ```sh
   node -e 'const k=require("crypto").generateKeyPairSync("ed25519"),kid="k1";console.log(JSON.stringify({[kid]:k.publicKey.export({format:"jwk"}).x}));console.log(JSON.stringify({...k.privateKey.export({format:"jwk"}),kid}))'
   ```

5. `npm run deploy` (writes the tables, then the Worker), then `npx cf workers secrets update` for each secret. Until
   the secrets are there it answers 500.

| Secret                                     | What                                               |
| ------------------------------------------ | -------------------------------------------------- |
| `BETTER_AUTH_SECRET`                       | 32 random bytes or more: `openssl rand -base64 32` |
| `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` | the OAuth app                                      |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | the OAuth client                                   |
| `RELAY_KEY`                                | the private JWK with its `kid`                     |

**To rotate `BETTER_AUTH_SECRET`:** everybody signs in anew, and each computer takes its new secret within a quarter of an hour. A phone that got in
by a leaked one stays in its computer's list until the person removes it: tell them to look.

**To rotate the relay key:** add the new public key to the relay's `KEYS` beside the old one and deploy the relay; put the new
private key in `RELAY_KEY`; 15 minutes later take the old one out of the relay.

Leave logs off. The free plan is enough to start; D1's daily writes (100,000) go first, since every request counts its tries.

## Later

- **Paid things** (sandboxes, vaults, teams): new routes under `/v1/`, their tables in a new file in `migrations/`, keyed by
  the account. Nothing of them is here.
- **Teams:** Better Auth's `organization` plugin. Add it in `src/auth.ts`, migrate its tables (`organization`, `member`,
  `invitation`, a column on `session`), list its routes in `src/index.ts`. Today every check is `userId`; a team changes those
  checks, and a member then joins with their own `sub`, which the relay already allows.
