# Plug-ins

A plug-in is one folder here. It can give **tools** to agents and keep **data** of its own; the screens
are in Blood, in `ui/screens`. A tool is written once, in `routes.json`: the hub
gives it to the screens, to agents over MCP, to the `intra` command and to other plug-ins, under one
permission check. Nothing outside the folder is edited to add a plug-in.

## Start

```
./dev new notes            # plugins/notes: its own data and one tool, answered by a Blood program
./dev test plugins/notes -k "<words>"   # its program's tests named so
./dev serve                # a real hub with it (./dev serve -- <cmd> runs one command against it)
```

The scaffold works as made. Grow it; keep its shape.

## The folder

```
plugin.json        name, version, icon; "provides" and "programs" when it serves routes
routes.json        the plug-in's own routes: its tools (optional)
program/           the code that answers routes.json (only with routes.json), built into
                   ./<id>-program: Blood (blood-sdk is what it calls)
```

The id is the folder's name: lowercase letters and digits, starting with a letter and with no dash —
route names are `<area>.<verb>` in lowercase, and the id is the `<area>`. It may not be one of the hub's
own route sets (`contract/routes/*.json`).

## Data

Every plug-in has its own store: JSON values by key, kept by the hub across restarts, updates and
removing the plug-in. No program and no permission are needed.

| Route         | Input          | Does                                                          |
| ------------- | -------------- | ------------------------------------------------------------- |
| `data.get`    | `{key}`        | `{value}`, null when not set                                  |
| `data.set`    | `{key, value}` | writes it; followers see it. With `was`, only over that value |
| `data.delete` | `{key}`        | removes it                                                    |
| `data.list`   | `{prefix?}`    | `{sequence, entries: [{key, value}]}`, ordered by key         |

A screen follows a prefix live with `data.list`: a write from
anywhere (a screen, its program, an agent's tool) shows at once. Keys are any text; use one prefix
per kind of thing (`notes/<id>`). Leave `plugin` out: a call reaches the caller's own data.

## Tools: `routes.json`

The plug-in's routes, in the hub's route-set format ([`contract/README.md`](../contract/README.md)):

```json
{
  "set": "notes",
  "version": "0.1.0",
  "description": "What the set is for.",
  "types": { "Note": { "description": "…", "type": "object", "properties": {…}, "required": [] } },
  "routes": [
    {
      "name": "notes.add",
      "description": "One line: what it does and when to use it. Agents read this.",
      "access": "write",
      "agents": true,
      "permission": "notes.write",
      "budgetMs": 200,
      "input": { "description": "…", "type": "object", "properties": {…}, "required": [] },
      "output": { "description": "…", "type": "object", "properties": {…}, "required": [] },
      "example": { "input": {…}, "output": {…} }
    }
  ]
}
```

- `set` is the plug-in's id; every route is `<id>.<verb>`; every `permission` is `<id>.<name>`.
- Every route, type, property and event has a `description`. Schemas are the subset the contract
  README lists (`object`, `array`, `string`, `integer`, `number`, `boolean`, `enum`, `$ref:
  "#/types/<Name>"`, `nullable`). `access` is `read`, `write` or `delete`.
- `"agents": true` makes it an MCP tool named `<id>_<verb>` (`notes_add`) with the input as its schema.
- `"local": true` answers it only on this machine: a caller from anywhere else is refused.
- `"fenced"` is for an agent's route that writes: a chat that came from another computer, below full access, is refused it.
  `"all"` of it, or `"own"`: all but what names that chat's own `threadId`.

The hub reads `routes.json` when the plug-in loads and refuses the plug-in, naming the file and the
route, when it is wrong. Once loaded, the same route is:

| Who                | How                                                                                       |
| ------------------ | ----------------------------------------------------------------------------------------- |
| an agent           | the MCP tool, with an agent's token (`POST /mcp/token {"agent": true}`)                   |
| the person's shell | `intra notes add --title Hi` (`intra notes` lists the routes)                             |
| another plug-in    | `"uses": {"routes": ["notes@0"]}` and `"permissions": ["notes.write"]` in its plugin.json |

A set under `"uses": {"optional": [...]}` instead is called when some plug-in serves it, and the plug-in runs without it. It may not be called as the caller (`call_as`).

The one check is the hub's: a plug-in's own token may always call its own routes and data; an agent's
token may call routes marked `agents`; another plug-in needs the route's permission.

Agents use the same routes over MCP: `POST $INTRA_HUB_URL/mcp` with the agent's token
(`Authorization: Bearer <token>`), JSON-RPC 2.0 methods `initialize`, `tools/list` and `tools/call`
(`params: {"name": "<id>_<verb>", "arguments": {…}}`):

```sh
TOKEN=$(curl -s -X POST $INTRA_HUB_URL/mcp/token -H "Authorization: Bearer $INTRA_HUB_TOKEN" -H 'Content-Type: application/json' -d '{"agent": true}' | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')
curl -s $INTRA_HUB_URL/mcp -H "Authorization: Bearer $TOKEN" -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}'
curl -s $INTRA_HUB_URL/mcp -H "Authorization: Bearer $TOKEN" -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"notes_add","arguments":{"title":"Hi"}}}'
```

## Programs

`routes.json` needs code on the hub's side to answer it: a program. A plug-in with only
data has none. Declare what it serves with `provides`, and how the program starts in `programs`:

```json
"provides": ["notes@0"],
"programs": { "routes": { "command": ["./notes-program"] } }
```

- `provides` lists the contracts the plug-in serves, each `<set>@<major>`: its routes program
  answers every non-`providers` set there, and a `providers` program serves `providers`.
  `uses` (above) lists what it calls; one nobody provides is refused at load. Two plug-ins may
  provide the same set: the first by id serves it.
- The hub starts it on the first call to one of its routes, restarts it when it dies, and stops it
  after ten idle minutes (`"warm": true` starts it with the hub and keeps it up). Its output goes to the
  hub's log. A command names the shipped program in the plug-in's folder (`./notes-program` and the like), built
  from the plug-in's own `program/` folder.
  A program that macOS must know by itself, for its permissions, is an app of its own (`plugins/computer/app`,
  made by `scripts/plugin-app.sh`): a hub our team signed starts computer use's as answerable for itself, and that one alone.
- Its environment: `INTRA_SOCKET` (the unix socket to listen on), `INTRA_HUB_URL` and `INTRA_DATA`
  (a folder of its own for files). Its token is all that its input holds (read it to the end): with it
  the program calls the hub as the plug-in (`POST <url>/rpc`, `Authorization: Bearer <token>`).
  It takes calls on its socket from the hub that started it alone.
- The wire is JSON-RPC 2.0 over HTTP, `POST /rpc` on that socket. It answers `program.routes` with
  `{"sets": [{"set": "<id>", "version": "<routes.json version>", "routes": ["<id>.add", …]}]}`, then
  every route by its name: `params` is the input, `result` the output. An output's optional `did` says
  what the call did in plain words (`Opened example.com, clicked “Send”`), and a chat shows it as the call's row. Every forwarded call also
  carries a top-level `caller`: `{"kind": "person"}`, `{"kind": "agent", "id": "<token id>"}` or
  `{"kind": "plugin", "id": "<plug-in id>"}` — who called, from the hub's reading of the bearer
  token. An agent of a chat also has its `thread`, and with `browser.run` the `folder` that chat works in, when the
  hub knows it. It is the hub's word, written by the hub: a `caller` in the call's params is ordinary
  data the caller sent, never who called. Errors: `-32602` input it does
  not take, `-32601` a route it does not serve.
- A call forwarded to a plug-in that declares `uses` also carries a top-level `delegate`: an
  unguessable handle, good to that program alone and only while the call is open. A route whose work
  is "run this as whoever asked" (`browser.ask`) presents it
  beside its own token (`X-Intra-Delegate`), and the hub allows each such call only on a route of a set the plug-in declared in
  `uses` and only where both the program and the caller could call it on their own — an agent's
  handle reaches agent routes and never the person's, and never a `data` route. It dies when the
  call answers, and a call from no caller carries none: a program that declares no `uses` cannot
  act as anyone.
- A delegated call is never handed back to the program that made it. The router skips that program
  and picks the next provider that claims the route, so such a call
  reaches the attached shell (which claims the routes it serves natively, in its `program.routes`
  hello), and a route only that program serves is refused as a loop instead of re-entering it. A
  call a program makes as itself (its own token, no handle) is an ordinary caller: the hub cannot
  tell it from one, and it is served the route it asks for.

The scaffold's `program/main.blood` answers all of this through `plugins/blood-sdk`: add a line to
`call` per route.

### Blood

A new program is Blood (`program/package.blood`; the version is `plugins/blood-sdk/VERSION`, and a
missing one prints the command that installs it). `./dev setup` fetches the pinned packages; no build
touches the network. `./dev new`'s plug-in is built, checked and tested by `./dev test`, `./dev check`,
`./dev qa up` and delivery like any other; its `program/*_tests.blood` run with `./dev test <id> -k <words>`.
`scripts/blood.sh` is the one door to Blood. A program that runs git does it through `plugins/blood-git`
(`Dep { name: "git" }`), never by a command of its own. Load the `blood` skill before writing it.

### Tool programs (`mcp`)

A plug-in with the `native` permission may ship a stdio MCP server
(`"mcp": {"command": "./bin/server", "args": [], "env": {}}`) that agents start from its snapshot.

- It never calls the engine back. It gets no credential of the hub's. A plug-in that needs the hub uses its routes program, which gets a
  token of its own.
- Agents see it as `plugin-<id>`. That prefix is the plug-ins' alone: a person's own server can't
  take it.
- If it fails to start, the turn shows a failed `start` tool row for it.
- macOS and Linux only. Windows is unsupported for now: untested, and no Windows build ships.

## Tests

- `./dev test plugins/<id> -k "<words>"` runs the tests of its Blood program (`program/*_tests.blood`) named so.
- A screen's stories run with the path of one
  story file ([`ui/stories/README.md`](../ui/stories/README.md)).
- `./dev check` checks what the diff touches.
- `./dev serve -- <cmd>` runs `<cmd>` against a real hub (`INTRA_HUB_URL`, `INTRA_HUB_TOKEN`, `INTRA_ROOT`,
  `INTRA_BIN`: the `intra` CLI path it serves — in a dev tree `intra` is not on `PATH`, so run
  `$INTRA_BIN notes add …`), for calling a tool end to end. `./dev serve` prints that path.

## Delivery

Every folder here with a `plugin.json` ships with the app and reaches a running Intra with each
delivery: the hub loads its `routes.json` and programs. No list to add it to.
