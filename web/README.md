# The page a phone opens

`my.intra.computer`: a person signs in and is in their chats, through
[the relay](../relay/README.md), end to end ([`LINE.md`](../relay/LINE.md)). Static files alone, one Cloudflare Worker with no
code. The screen is [`ui/webchat`](../ui/webchat)'s wasm, the line [`ui/webline`](../ui/webline), the road between them
[`ui/hub/road.js`](../ui/hub/road.js); `src/` is what only the page does: sign-in, finding the computer, and its few states.

**The computer** is found by the account ([`GET /v1/computers`](../accounts/README.md)) and lets in whoever is signed in to it. Every other computer of the account is reached by a line of its own, so their chats stand in the one list; when the picked one is off, the page opens on another that is there. The hub's public key is pinned in IndexedDB beside the phone's own, whose private half no script
can read. No credential is kept: the token is asked with the sign-in's cookie ([accounts](../accounts/README.md)).

**A server that serves other code can do all the page can** (LINE.md), so: scripts from this origin alone, none on the page,
no third party, no framing, no referrer. Each file is named by what is in it; `index.html` is never kept.

## Run

```sh
npm ci && npm run check
npm run build     # builds the screen (scripts/web-screen.sh: Blood, clang and wasm-ld 19) into dist/, and tries a deploy
../scripts/web-road.sh   # the whole road on this machine, in headless Chromium at a phone's size
```

`npm run deploy` first uses the screen as a phone does (`ui/webchat/prove-phone.mjs`, needs Playwright on `NODE_PATH`) and goes no further when that fails. Then it puts `dist` at the domain in `cloudflare.config.ts`; accounts' `WEB_URL` must name it. Leave logs off.
