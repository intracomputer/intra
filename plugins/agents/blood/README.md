# The agents program, in Blood

One program that answers `plugins/agents`' routes (`contract/routes/providers`) over the hub's socket: threads, turns,
providers. It is written from T3 Code's TypeScript (https://github.com/pingdotgg/t3code at `9d2b91c7a`), and takes only what
a working screen or a launch feature calls.

## Still open

- OpenCode's Code Mode scripts and image jobs in the background are not listed and hold no idle session.
- Antigravity: helpers aren't taken up again after a restart (they end with the program), a chat isn't named while the
  profile has hooks or servers of its own, and T3 drops a session's server that the profile's `mcp_config.json` also has.
- Kiro: tried on T3's recordings only, never on a real one. It is signed in to in a terminal, can't take an API key, and how
  full its context is isn't shown.
- Cursor: tried on recordings and in a few real chats on its Free plan, where only Auto runs. It is signed in to in a terminal.
  It changes files without asking, whatever a chat may do: only commands and servers' tools ask. A model picked here becomes
  its own default too. A question with several right answers isn't asked, and how full its context is isn't shown.
- fx: tried on T3's recordings only, never on a real one. It is signed in to in a terminal, each of its backends by itself.
  In a chat that asks first, a helper of its own that needs leave waits until Stop: fx tells nobody. Its skills, notices and
  summing up aren't shown.
- Muse: tried on recordings only, never on a real one. It is signed in to in a terminal.
- Pi: tried on T3's and Paseo's recordings only, never on a real one. It can't ask before it acts, so only a Full access chat
  runs. No MCP servers, no rewind. Of its extensions' tools, to-do lists (Pi's `todo.ts` example, rpiv-todo), questions
  (rpiv-ask-user-question) and helpers (pi-subagents, tintinweb, gotgenes, edxeth) show as such. A helper has no chat of its
  own. One left in the background is heard of only while the turn is on: its completion makes Pi work on its own
  afterwards, which stops the session. pi-goal-x and codemode stay plain tool rows.
- The others (`others`: Grok Build, GitHub Copilot, Gemini CLI, Devin, Oh My Pi and more): played on T3's recordings of Grok Build. Eleven of the
  30 were greeted for real, signed out; Devin, Hermes, goose, Mistral Vibe, Amp, Junie, and the thirteen added after
  (MiniMax Code to Hoplite in `known()`) never. None had a real chat. GitLab Duo (`duo`), Cortex Code (`cortex`) and Dirac (`dirac`) are left out:
  other programs have those names. Each is
  signed in to in a terminal, and only one that is installed is listed. Helpers aren't shown, a command left running by a turn that
  failed isn't either, Kimi ends a failed turn as if it went well, and a message to Copilot waits until its turn is over.
- Kiro, Cursor, fx, Muse and the others are signed in to by their own command (`sign_in_line`), which Settings runs in a terminal in its
  dialog; `providers.check` then asks the agent again. Tried with a stand-in only, never with a real account.
- Installing: Claude, Codex and the sixteen of `offers()`. Each of the sixteen was installed for real once and greeted signed out (29 December
  2026). They go in `programs` in Intra's folder, with only a link in `~/.local/bin`. The registry is
  asked every hour whether one of them has a newer version; Settings offers it, and it comes on the person's press alone, beside the old one,
  which goes once nothing runs from it. Claude and Codex keep themselves new, and nothing takes an agent away yet. No agent that needs Node is installed (Gemini, Cline, Qwen, Auggie, Codebuddy, DeepAgents, GLM, MiniMax), nor one with neither a
  seal of Apple's nor a sum (Cursor, Stakpak, VT Code): those are got from their makers. Devin's manual pages aren't kept: no seal covers them.
  On Linux only Claude, Codex and OpenCode, where the maker's SHA-256 takes the seal's place; on Windows none.
- Claude: what a typed command that runs apart does is shown when it ends, not as it goes.
- Of T3's agent tools: send modes and secrets.
- Of T3's PR watching: checks a person must first allow to run (they count as pending), merge queues, required rebases and an end time.

## Packages

Each compiles alone, and a file has one owner. A slice depends on `contracts`, `native` and the shared
packages (`intra` and `git`, which are `plugins/blood-sdk` and `plugins/blood-git`; `acp`, for the agents that speak it), never on another slice.

| Package       | What it is                                                                                       | Lane |
| ------------- | ------------------------------------------------------------------------------------------------ | ---- |
| `native`      | SQLite. `patterns_tests.blood` has the idioms below. Child processes are the SDK's (`intra`)     | base |
| `contracts`   | Wire and domain types, ids, times, and every service with its errors (`*_service.blood`)         | base |
| `main`        | Wires each slice by its `Live`, `run`, `stop`. A slice adds only what its `stop` needs, by name  | base |
| `store`       | The database, projections, event log, outbox, receipts, projects, kept files, purge              | a    |
| `core`        | Commands, runs, turns, queue and steers, provider sessions, ingesting, checkpoints, recovery     | b    |
| `claude`      | Claude's driver, and what the app asks of its CLI: accounts, sign-in, models, limits, `/` list   | c    |
| `codex`       | Codex's driver, its app-server client, and the same questions                                    | d    |
| `opencode`    | OpenCode's driver, its server client, and the same questions                                     | e    |
| `acp`         | The Agent Client Protocol, for any agent that speaks it: its processes, chats, turns and rows    | g    |
| `antigravity` | Antigravity on `acp`: what tells `agy` from another agent, its sign-in, models, skills, limits   | g    |
| `kiro`        | Kiro on `acp`: its start, its own words put in the protocol's, its models and who is signed in   | g    |
| `cursor`      | Cursor on `acp`: its start, its own words put in the protocol's, its models and who is signed in | g    |
| `fx`          | fx on `acp`: its start, its own words put in the protocol's, its backends, models and sign-ins   | g    |
| `others`      | Every other agent on `acp` that is on this Mac: how each starts, its models and who is signed in | g    |
| `muse`        | Muse Code's driver, its host process (`muse serve`) and its lines of JSON                        | g    |
| `pi`          | Pi's driver, its RPC process, and the same questions                                             |      |
| `providers`   | The registry in front of the drivers (`Adapters`), the list the app shows, titles                | e    |
| `installs`    | Puts an agent on this machine from its maker, on the person's press: thirteen of them (`offers()`)   |      |
| `tools`       | An agent's own tools: its MCP server, children and their answers, PR watch, schedule, secrets    | f    |
| `routes`      | Our routes, in the app's words                                                                   | f    |

A slice's `live.blood` exports `Live` (the bundle of layers it answers with), `run()` (its own work, which ends after
`stop`) and `stop()`, which returns once that work is over and what must be kept is kept: the program ends right after. The rest is its own. A stub answers `contracts.NOT_YET` until its lane fills it.

A change to `contracts` is its own small commit, merged into `blood/agents` first and told to the lanes: it is the one
package everybody compiles. Add a field with a default and nobody breaks.

## How the slices meet

- A route or a tool calls `Orchestrator.dispatch(command)`. The core plans it and calls `Events.commit`: one transaction
  for the events, the projections, the receipt and the effects. Effects then run from the `Outbox`, by lane.
- The core opens a session through `Adapters.open` and speaks to it with `Adapters.call`. A driver answers what it does
  through `AdapterEvents.tell`, in order, until `Ended`; the core's one ingestor takes them and writes. So a driver never
  reads or writes the store.
- A screen that follows waits: `Events.wait(thread, sequence, ms)`, then `Events.after(…)`. No subscriber holds a queue.
- What a running command prints is told as `CommandOutputDelta` on that same line, and never stored: the ingestor hands it
  to `CommandOutput`, which keeps a bounded text of each command (64 KB, cut back to its newest 32 KB) in memory. A follower
  hears of it through `Events.wait_printed`, tells it at most ten times a second and only from where it changed
  (`row.text`, `at`). The write that ends the command takes the text when the provider told no output of its own. Codex
  and `acp` are told what is printed; Claude writes it to a file, which `claude/command_output.blood` follows.
- Files, clock, random, environment: std's own services (`std.sys.Fs`, `Clock`, `Random`, `Env`), which tests replace
  (`std.sys.Clock.Fixed`, `std.sys.MemFs`). A command that runs and
  ends: `std.sys.run_bytes`. A process we talk to: `intra.Processes`. The database: `native.Db`, held by `store`
  alone.

## Commands

    scripts/blood.sh check plugins/agents core     one package: about a second after an edit
    scripts/blood.sh test plugins/agents core -k <words>   its *_tests.blood named so
    scripts/blood.sh build plugins/agents <out>    the whole program

    scripts/hub-tests.sh '^TestClaude'

Without `<out>` the build goes to `plugins/agents/agents-program`, which the last one, the hub's own tests, runs.

The first three copy the sources to `~/Library/Caches/intra-blood/work` and keep Blood's store warm there; the copy's
`.from` names the plug-in's own folder, for a test that needs its files. `blood check` in this folder
itself doesn't work: the SDK is a member only in the copy.

`main` came in with new contract files? `./dev setup` remakes `contract/generated`, and the program is built for that version.

## Effect's patterns in Blood

Whole and running in `native/patterns_tests.blood`.

**Service** (`Context.Service`): `pub shareable service Tally { fn add(name: str) -> u64 fails { Refused }; }`, called as
`Tally.add("a")?` from any function that says `needs { Tally }`. `shareable` lets forked tasks use it.

**Layer** (`Layer.effect`): the state is made with `let`, ended with `defer`, and shared by every call.

    pub layer Tally.Kept: Tally {
        let counts: std.sync.Shared<std.sync.Mutex<Map<str, u64>>> = std.sync.Shared.new_mutex(Map.new())
        defer drop_counts(move counts)
        fn add(name: str) -> u64 fails { Refused } { counts.with_mutex { mut all => … } }
    }

`?` goes inside the `with_mutex` block, not after it. Never call another service with a lock held.

**Typed error** (`Schema.TaggedError`): a struct, or an enum when callers tell cases apart. `fails { E }`, `fail E { … }`,
`try { … } catch { contracts.StoreError.Failed { cause, .. } => …, other => … }`: an arm names its type in full. A `_ =>` that swallows is a bug unless a comment says why.

**Scope** (`Effect.scoped`, `acquireRelease`): `defer` right after taking a thing. Tasks live in a `scope { … }`; each
`fork` is joined before it ends, or the compiler refuses.

**Stream** (`Stream`, `PubSub`): a channel with one reader, or a sequence to wait past when there are many.
`while line.recv() …` ends when the line is closed and empty.

**Queue and workers** (`Queue`, `forkIn`): a loop can't move a value into a `fork`. The queue is a service; the loop waits
on a bell and forks a task that takes the job itself. Tasks that come for as long as the program lives go in an
`intra.Crew` (`plugins/blood-sdk/crew.blood`; `serve.blood` uses it), which joins each one that ended; a few that end
together go in a linear `Vec`:

    let running: Vec<std.tasks.Task<(), std.tasks.NoError>> = Vec.new_linear()
    while Jobs.waiting() { running.push_linear(fork { work() }) }
    running.drain_with { move task => std.tasks.Task.join_ok(move task) }

**A task that waits holds a thread, and there are about 250** (253 measured on this Mac; the 254th fork waits for one to
end). So at most two for a live provider session, one for a followed route, and none that only sleeps.

**Streamed route**: `Routes.call(call, mut out)`. `out.tell("event", json)` sends one event and says whether the caller is
still there; `out.alive()` asks without one. Then answer `"null"`, or a last result.

**Retry** (`Schedule`): `loop (tried: u64 = 1, wait_ms: i64 = 200) { … continue(tried + 1, wait_ms * 2) }` on
`std.sys.Clock`, so a test doesn't wait.

**Interrupt** (`Effect.interrupt`): there is none for a blocked read. End what it reads: close the channel, signal the
child (`intra.Processes.signal`), let the reader fall out.

**The MCP servers a session gets**: `AgentTools.server` (Intra's own) and `AgentTools.connected` (the person's, from
Settings). A driver hands both over and tells how each connected one started with `AgentTools.started`.

**Another agent that speaks the protocol** (`acp`): a line in `known()` of `others`. One with words of its own: a package with its `About` (what it can do) and its own words, as
`kiro` is, and an arm for it in each function of `Agents` in `main/main.blood`, which hands `acp` the right one by its name.

**An agent that works on after its answer** (`acp`, when `About.goes_on`): `lasting.blood` holds the turn open while its
commands or helpers run, `wakes.blood` keeps what it says between turns for a turn of its own, and `helpers.blood` shows
the helpers that `Agent.beside` tells of. `contracts.agent_chat` is the chat an agent of any provider's agent gets.

**Accounts of a CLI with a folder for each** (`contracts/homes.blood`, for Codex and Antigravity): kept in `<driver>.json`, the
added ones' folders in `<driver>-accounts`.

**Antigravity's profiles** are Intra's own, one for each account (the first in `providers/antigravity`), so a sign-in in a
terminal doesn't count there. Only `providers.sign-in` may start one.

**A provider's failure in words**: `contracts.provider_failure`, which hides secrets. `contracts.without_secrets` for any
other provider text that is shown.

**The program's folder and environment**: `contracts.Folders.data()`, `contracts.Environment.all()`. `std.sys.Env` can't be
behind a shareable service, so `main` reads both once.

**The hub**: `intra.Hub.call(method, json)`, or `call_within(method, json, ms)` where the caller shouldn't wait for good.

## Avoid

- `pkg/tls`, `pkg/http/tls` and `std.crypto` for anything secret. Fetch over HTTPS with the system's `curl`. SHA-256 in
  `ids.blood` only shortens names.
- `std.Map` for keys that come from a model, a file or the network: `std.SecureMap`.
- `std.tasks.fiber_sleep`: the tasks its thread forked may never start while it waits (31 to 39 of 40 rounds here).
  `std.sys.Clock.sleep`, or a channel's `recv_timeout`.
- A second way to do a job one package has: time (`contracts.now`), ids (`contracts.*_id`), C calls (`native`, `intra`), git (`git`).
- Views kept past their owner. Take the owned form (`text[0..4].clone()`); the ownership checker still accepts some unsafe
  programs, so plain and owned is also the safe form.
- Large enums of data with a derived codec (below).

## Blood: what stopped us on 0.0.19, and the way round (not tried again since)

- **`inconsistent unit input for 8:NNN`**, with no place: one derived codec is too wide (27 variants of structs). Give each
  variant its struct with its own codec and dispatch on `type` by hand, as `TurnItemKind` and `DomainEventKind` do.
- **`step_budget_exceeded`** on a derive: the same cause. Commands have no codec at all; routes build them.
- **`flatten`** works on structs, not on enums: `TurnItem.to_json` joins the two objects by hand.
- **`Option<Option<T>>` with `omit_empty`** writes null for `.Some(.None)` but reads null as `.None`.
- No type aliases, no generic services, no closures in fields or with `needs`: ids are `str`, and each driver has its own
  service with the same calls.
- `str` doesn't cross to C; `std.ffi.CStr` inside `provide { std.mem.Arena }` does. A package that wires a layer that
  reaches C needs `allow_ffi: true` on that dependency.
- A dependency is handed the capabilities it uses (`caps: [.Fs, …]`), all the way down.
- A package that provides a layer that reaches C needs `ffi: Ffi { symbols: [] }` itself, and that layer binds its own
  extern service: one that needs `std.os.Libc` can't be provided outside std.
- `std.sys.Net.accept` fails on a Unix socket: `std.sys.Unix.accept`.
- `blood test` leaves a worker process behind; `scripts/blood.sh` ends its own.
- A block that uses services can't be passed on by the function it was given to; that function calls it directly. So a
  helper of your own can't wrap `with_mutex` around such a block.
- `unsupported construct: unsigned_dep` on a layer: move the direct call to another service (`Work.nudge()`) out of the
  layer's body into a named function.
- `superseded K2 test run`: a check and a test of the same plug-in ran at once. No test ran; run it again alone.
