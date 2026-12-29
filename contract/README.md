# The route contract

One folder per route set in `routes/<set>/` is the single source of the routes: `set.json` (the set's name,
description and `types`; no version — it is derived, below) plus one `<route name>.json` per route, so two lanes
adding routes to a set never edit the same file. `manifest.json` is the single source of a plug-in's
`plugin.json`. `node src/bin.ts gen` (or `node ../scripts/gen-contract.mjs`, hash-fast when unchanged) writes, per set, into
`generated/<set>/`: `types.ts`, `types.go`, `catalogue.json` (read by programs, the hub and the `intra` command, which reads them beside itself) and `catalogue.md`. `generated/` is a gitignored build product, never committed: `./dev setup/test/check/open/serve/deploy`, the bundle scripts and the House typecheck regenerate it before anything reads it. These are the hub's own sets. A plug-in's routes are its `routes.json`, in this same assembled format (`{ set, version, description, types, routes }`, version hand-written there), read by the hub when the plug-in loads with no generator run ([`plugins/README.md`](../plugins/README.md)); the hub's MCP door builds every tool from the loaded routes, its own and the plug-ins'. Another language is one more entry in `GENERATORS` (`src/gen/index.ts`).

A hub set's version is derived from its files (`src/load.ts` `derivedVersion`: FNV-1a 64 over each file's name
and bytes in sorted order, as `0.<hash mod 1e8>.0`), never hand-bumped — `set.json` with a `version` is refused. `set.json`'s `lead`, what an agent must read first, opens the set's `instructions` and every route marked `lead`, which then fits in 2048 letters.
The providers program's build script derives the same value from the same bytes, so its `program.routes` hello
always equals the hub's catalogue version. The browser set is the exception that proves the format: Chromium's
`intra_browser_routes.cc` pins its own literal version, and the hub exempts the browser set from the version
check (its hello version and extra routes are not policed), so the derived triple stays compatible without
Chromium changing. `browser-native` is that same shell's native half, under the same exemption: the person's
own verb set, with no guard, which the hub forwards as the `browser` route the shell announces today until
Chromium announces `browser-native` itself.

## A plug-in's manifest

`manifest.json` is the single source of a plug-in's `plugin.json`: its shapes only, written as a route set's `types`
with no routes, generated into `generated/manifest/` like a set's types. The hub's tests read plug-ins through the Go type, and
a plug-in's tooling through the TypeScript one. `uses` names what it takes from other plug-ins, each at a major:
`routes` (`<set>@<major>`), `views` (`<plugin>.<view>@<major>`) and `modules` (`<plugin>/<name>@<major>`); `views` and
`exports` name what it offers. A view's or module's major is its plug-in's `version`.

## A route set

A hub set on disk is its folder (`set.json` + one file per route, version derived); assembled — and as a
plug-in's `routes.json` — it is `{ set, version, description, types, routes }`. A hub set may also carry
`instructions`: when an agent should reach for its tools, which the MCP door says to one that may call them; and
`webText`: `true` when its answers carry text from web pages, which an agent then gets inside a fence, as data. A route:

- `name`: `<area>.<verb>`, lowercase; an area or a verb may carry hyphens (`browser-native.tabs`,
  `browser.download-pause`); it is the JSON-RPC method.
- `description`: one line on what it does and when to use it. A set with a route, input, output, event or property
  without one does not load.
- `access`: `read`, `write` or `delete`; `agents`: whether agents may call it (it becomes an MCP tool);
  `devices`: `true` on the routes a paired phone away from this machine may call (the hub's own contract sets
  it, never a plug-in's `routes.json`; left out on every other route, so a device's reach is closed by default
  and widened only here).
- `hubOnly`: `true` for a guard the hub asks itself: no token may call it (the person's, an agent's or a plug-in's
  all refuse), so a program's verdict can only come from the hub asking on a caller's behalf.
- `atHand`: `true` on the few tools an agent has whole from its first word. It knows the others by name and looks one up
  when it needs it, so they cost a chat nothing until then.
- `permission`: the grant it needs; `budgetMs`: its budget, for the whole call or a stream's first event.
- `input`, `output`: object schemas.
- `events`: named events it streams, each `{ description, data }`. Present means the route streams.
- `errors`: named errors the route can return, each a payload schema with a `description` (an object
  schema; empty `{}` when the error carries only `code` and `message`). The standard names match the
  hub's JSON-RPC error codes (`invalid` -32602, `forbidden` -32003, `unavailable` -32004, `changed` -32005), and
  the hub conformance test proves every listed error can be returned by that route.
- `list`: the route returns a list. Its input has an optional `watch`; without it the call returns the snapshot, with it
  the call streams `snapshot` (the output's shape) first, then changes. Snapshot and changes carry a rising `sequence`.
- `example`: `{ input, output, events? }`, checked against the schemas when the set loads.

Schemas are a JSON Schema subset that Go and TypeScript both turn into plain types: `object` (`properties`,
`required`), map (`object` with `additionalProperties`), `array` (`items`), `string` (`enum`, `format: date-time`),
`integer`, `number`, `boolean`, `$ref: "#/types/<Name>"` and `nullable: true`. A schema with no type is any JSON.
There are no unions: a shape with variants is one object with a `kind` field. A property is optional or nullable, never
both, so absent and null survive a Go round trip.

## Wire

JSON-RPC 2.0. A call is one request: `method` is the route, `params` its input. A stream's events are notifications
`{ "method": "event", "params": { "call": <request id>, "event": <name>, "data": … } }`, then the response.

- Socket: one message per frame; `{ "method": "cancel", "params": { "call": <id> } }` ends a stream early.
- HTTP: `POST <base>/rpc` with the request. A plain answer is `application/json`; a stream is `application/x-ndjson`,
  one message per line. Closing the connection ends it.
- Errors: `-32601` unknown route, `-32602` input that does not match the schema.
- Tracing: a call may carry a W3C `traceparent` (the HTTP header, or a `traceparent` field beside `method` on the
  socket); the hub continues that trace or starts one, and sends the program the header naming the call's span.

## The command

`cli/` builds `intra`, shipped at `Intra.app/Contents/Resources/intra/intra`: `intra <set> <route> [--<input> <value>…]
[--json '<input>']` calls any route with the person's token from `~/.intra/hub` (`$INTRA_ROOT` for another root), and
`intra mcp` serves the hub's MCP door on stdio with an agent's token. The hub links it at `~/.intra/bin/intra`; add
`~/.intra/bin` to `PATH` once.

## Checking a providers plug-in

`node src/bin.ts conform --base <url>` runs every thread route against a program, checks each answer and event against
the schema, the snapshot-then-changes order and each route's budget. It starts real threads: point it at a test
provider.
