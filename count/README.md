# Intra count

How many use Intra. A public release of the app sends one small message a day here (`hub/blood/state/count.blood`), unless the
person turned it off. One Cloudflare Worker on D1, apart from the accounts, so that a number can never meet one.

## What comes in

`POST https://count.intra.computer/v1/day`, at most 512 bytes:

```json
{
  "number": "0f3c…32 hex digits",
  "version": "0.1.5",
  "macos": "27.0",
  "chip": "M3",
  "browser": true,
  "agent": false
}
```

`number` is random, made by that install and forgotten when it is turned off. `src/message.ts` is the whole list: a field that is
missing or odd refuses the message (400), any other field is dropped. A second message on one day changes that day's row.

**Kept:** one row a day for each number, for 90 days; then only how many there were (`total`). **Not kept:** internet addresses, in rows
or logs (`observability` is off). Cloudflare holds an address for a minute, in memory, to let through 20 messages from it at each of its locations.

## The owner's page

`https://count.intra.computer/` opens with a key: `…/#<key>`, once for each browser. What stands behind `#` is sent to nobody; the page
hands it over once and gets a cookie. The Worker has only the key's SHA-256 (`OWNER_KEY_HASH`). A new key shuts out the old one:

```sh
key=$(openssl rand -base64 32 | tr "+/" "-_" | tr -d "=\n")
printf %s "$key" | shasum -a 256     # this is OWNER_KEY_HASH
```

Anybody can send a false number, so all of it is an estimate.

## Run

```sh
cd count && npm ci
npm test                      # builds it, then runs it in Miniflare; no account, seconds
npm run check                 # types
node test/made-up.js 8793     # the page with made-up numbers; prints its link
npm run deploy                # the tables, then the Worker
npx cf workers secrets update --help   # OWNER_KEY_HASH, once
```
