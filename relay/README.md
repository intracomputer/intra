# Intra relay

A host (a Mac, a Linux box, a sandbox) dials out, a client (a phone, another Intra) dials in, and this Cloudflare Worker passes
their frames between them. Frame bodies are opaque: encrypt them end to end ([`LINE.md`](LINE.md) is how a hub and its clients do). The relay never parses or logs them, and stores
them only while a host is away. It does see who connects, when, and how much, and it writes the headers and control messages
below, which are not authenticated to the other end.

One Durable Object per session: at most one host and 32 clients. Idle sessions hibernate.

## Wire format

**Connect:** WebSocket to `/v1/session/<session id>`, offering two subprotocols: `intra.relay.v1` and `intra.token.<JWT>`. In a
browser: `new WebSocket(url, ["intra.relay.v1", "intra.token." + jwt])`. The answer names `intra.relay.v1`. Never put the token
in the URL. Ids (session, device, account) are 1 to 64 of `A-Z a-z 0-9 _ -`.

**Token:** a JWT with header `{"alg":"EdDSA","kid":…}`, signed with Ed25519. Claims: `sub` account, `dev` device, `role` `"host"`
or `"client"`, `sid` session, `iat`, `exp` (at most `iat` + 900), and for a host `epoch`, its lease number (a whole number).

**Refused before the upgrade** (HTTP, `{"error":…}`): 401 `no_token`, `bad_token`, `expired`; 403 `wrong_session`; 404
`not_found`; 426 `websocket_only`. A browser cannot read these: it only sees the connection fail.

**Binary frames** (`id` is a device id in ASCII, `n` its length in one byte):

| Direction      | Bytes                                                              |
| -------------- | ------------------------------------------------------------------ |
| client → relay | `ref` (4 bytes, big endian, the client's own number), then `body`  |
| relay → host   | `n`, `id` of the client it came from, `body`                       |
| host → relay   | `n`, `id` of the client it is for, `body`; `n` = 0 is every client |
| relay → client | `body`                                                             |

**Text messages**, JSON with a `t`:

| To     | Message                                                 | Meaning                                              |
| ------ | ------------------------------------------------------- | ---------------------------------------------------- |
| host   | `{"t":"welcome","clients":["id",…]}`                    | first message                                        |
| host   | `{"t":"client","id":"…","here":true\|false}`            | a client came or went; `true` again: it reconnected  |
| client | `{"t":"welcome","host":{"here":true,"epoch":2}}`        | first message; without a host, `{"here":false}`      |
| client | `{"t":"host","here":true,"epoch":2}` / `"here":false`   | a host came (perhaps a new one) or went              |
| client | `{"t":"queued","ref":7}`                                | no host: the frame waits                             |
| client | `{"t":"dropped","refs":[7],"reason":"full"\|"expired"}` | it will never arrive: no room, or it waited too long |
| both   | `{"t":"token","exp":…}`                                 | your fresh token is accepted                         |

A host or client sends one text message: `{"t":"token","token":"<JWT>"}`, a fresh token (same `sub`, `dev`, `role`, `sid`; a
host's `epoch` the same or higher). The text `ping` is answered `pong` without waking the session.
**A host sends `ping` every 30 seconds, also while it is busy**: after 90 without one it is taken for gone.

**Close codes:** 1009 frame over 256 KiB · 4001 token expired or the fresh one refused · 4002 replaced by a new connection of
the same device · 4003 replaced by a host with a higher epoch · 4004 stale lease · 4005 32 clients already · 4006 reading too
slowly · 4007 too fast · 4008 a message that makes no sense · 4009 a host that stopped pinging · 4010 the session had its bytes of today. After 4002, 4003 or 4004, do not dial again with the same token.

## Behaviour to write against

- A new host needs a higher epoch than any before. The same device may reconnect with the same epoch. The highest is stored.
- A session stays with the account (`sub`) of its first host: a host of another account is refused with 4001. Clients may be of
  any account the token's signer lets in.
- One connection per device and role: the newest wins.
- Frames for a host that is away: at most 256 or 1 MiB of bodies, for one hour. They arrive once, in order, after `welcome`,
  and may come from a client that is not in its list. An `expired` notice waits for a client that left (the last 256 are kept).
- Delivery is at most once. A host that vanished without closing looks present for up to 90 seconds;
  frames sent to it then are lost. Put request ids inside the body and retry.
- Expiry is checked when the session next wakes, not by a timer: an expired connection gets and gives nothing, but may stay
  open while nothing happens. Refresh a minute or two early.
- Act on a close frame when it arrives; do not wait for the TCP connection to end.
- Rates, per second, a burst being five seconds' worth: 100 messages and 4 MiB per connection, 200 and 8 MiB per session
  (`cloudflare.config.ts`). Over the session's rate, clients are closed and the host is not. More than 2 MiB unsent closes a socket.
- About 60 dials a minute per account (`sub`) at each of Cloudflare's locations, 429 past it.
- 20 GiB a day per session, both ways together, a message counting as at least 4 KiB, days being UTC's. Then all are closed with 4010, and so is who dials before the next day.

## Run

```sh
cd relay && npm ci
npm test          # builds, then fake hosts and clients against Miniflare; no account, about 25 s
npm run check     # types
npm run dev       # http://localhost:8787, with KEYS from .dev.vars
```

## Deploy your own

1. Make a key pair. The private half stays with whatever signs your tokens, never in a repo:
   `node -e 'const k=require("crypto").generateKeyPairSync("ed25519");console.log(k.publicKey.export({format:"jwk"}).x);console.log(k.privateKey.export({type:"pkcs8",format:"pem"}))'`
2. Put the public half in `KEYS` in `cloudflare.config.ts`: `{"k1":"<x>"}`. Several keys, by `kid`, let you rotate.
   For `npm run dev`, a `.dev.vars` file: `KEYS='{"k1":"<x>"}'`.
3. Set your address in `domains`, then `npx cf auth login && npm run deploy`. The free plan is enough to start. Leave logs off: they would hold tokens and addresses.
