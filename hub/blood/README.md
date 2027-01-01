# The hub, in Blood

The hub and the `intra` command. It opens the data folder an earlier app left and changes no file's format, so the app
before it can open the folder again.

| Package     | What it is                                                                             | Lane  |
| ----------- | -------------------------------------------------------------------------------------- | ----- |
| `contracts` | The shared types, and every service between the parts                                  | door  |
| `parts`     | Wires each part by its layers, `run` and `stop`; `main` and `test-hub` start it        | door  |
| `main`      | The hub's program: its flags, its start, its end and the hand-over                     | main  |
| `deliver`   | Versions of the plug-ins and the hub: placed, shared, served, handed over, removed     | main  |
| `command`   | The `intra` command: any route by its name, `intra browser`, `intra pair`, `intra mcp` | main  |
| `test-hub`  | The hub as a test's program, never shipped: unsigned programs, tokens on its stdin     | door  |
| `door`      | The socket, routes, calls and streams, `/mcp`, files as they go out                    | door  |
| `programs`  | The route registry, plug-ins read and checked, and their programs' runs                | door  |
| `state`     | Everything kept or followed, files over HTTP, timings                                  | state |
| `trust`     | Tokens, permission, devices, the line, signatures                                      | trust |
| `line`      | The line's handshake (Noise IK) and frames, over the system's own primitives           | trust |

A file has one owner. A part depends on `contracts` and `intra` (the SDK), never on another part, but `door` and `deliver` on `programs`, and `trust` on `line`, which knows of no hub. A change to `contracts` is
its own small PR, merged first and told to the others.

## How the parts meet

- **One task waits for every connection**, callers' and programs' alike: a poller (`std.sys.Poll`). Work is done by a few
  workers. A task that waits holds a thread and there are about 250, so a stream never has one.
- **Most calls never leave that task**: `door.Router.at_once` decides what needs no waiting, and a program's answer passes
  through as it comes. What `State.quick` names is answered there too: from memory, never over a file. Only what may wait (`Router.take`) goes to a worker, over the `Desk`.
- **Following**: `State.call` answers `Follow` with the first event and keeps a bounded queue. On a change it rings
  `Bell.ring(call.number)`; the door asks `State.changes(number)` when the caller's socket has room, so a slow reader waits in
  that queue and nowhere else. `State.left(number)` when the caller goes.
- **Who may**: the door hands `trust` what it saw (`Presented`), and gets a `Verdict`. `Held` rings the same bell.
- **Programs**: a call takes `Programs.pick` and `reach`; `Wait` rings the call's bell once its program serves, so no worker
  waits for a start. Who asks the browser before its shell has come is rung the same way (`awaits`). One that breaks off is asked once more at the program's next run. `Admission.program` clears each run.
- **The hub's own calls** (`Forward`, `Ask`) go over the `Desk` to the same connections: there is no second client.
- **Order**: the door's layers need no other part. `state` may use them. `trust` may use the door's and `state`'s. What needs
  the others runs in `run`, not in a layer.

## The hub's flags

A flag nobody passes isn't there.

| Flag or word                | Who passes it                                                                                                                                                            |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `--root`                    | the app, `scripts/dev-serve.sh`, the tests. A folder named `.intra` is the person's own, whatever HOME says: only `/Applications/Intra.app`, on its own profile, gets it |
| `--listen`                  | the same; only 127.0.0.1 is taken                                                                                                                                        |
| `--seed`                    | the same: the app's bundle, copied in when it is newer than what is served                                                                                               |
| `share <before> <building>` | `scripts/share-guard.sh`, as a version is built                                                                                                                          |
| `INTRA_WALK`                | the drives: a hub on a throwaway root that shows no dialog                                                                                                               |
| `INTRA_ATTACH_WITHIN`       | the drive that quits: how long the hub the browser started waits for its shell                                                                                           |

## Commands

    scripts/blood.sh check hub [state]     types, ownership and lints, of all or of one package
    scripts/blood.sh test hub [state] -k <words>   its *_tests.blood named so
    scripts/blood.sh build hub <out>       the hub
    scripts/blood.sh build hub <out> test_hub   the hub for the tests below
    scripts/blood.sh build hub <folder>/intra command   the command; the hub knows it by that name, beside the hub

## Windows

Experimental, as Blood's own Windows is, and tried under Wine alone, never on Windows.

| Program       | Under Wine                                                                                                                                      |
| ------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| `intra`       | works                                                                                                                                           |
| hub           | serves, starts its programs and proves them (`trust/WINDOWS.md`). Takes no delivery                                                             |
| `git`, `code` | answer their routes. `code` asks for sets whose programs can't all run there yet                                                                |
| `agents`      | a recorded Codex chat plays through an npm-style `codex.cmd`. Chats are not named (`/bin/sh`), and paths in places are still taken as Unix ones |
| `terminal`    | builds. Not run: Wine 9's ConPTY ends `cmd.exe` at once                                                                                         |
| `files`       | lists and reads. Saves nothing; its folder watch is a call Wine 9 lacks                                                                         |

A program and the hub speak over 127.0.0.1, each proven to the other (`plugins/blood-sdk/proof.blood`).

    hub/blood/windows-check.sh hub command.main                             its Windows IR, on a Linux machine
    LLVM_MINGW=<dir> hub/blood/windows-check.sh hub main.main <out>.exe     and a trial link for Wine
    LLVM_MINGW=<dir> hub/blood/windows-check.sh prove <out>                 what `windows-prove.ps1` takes to a Windows

- Each `windows.c` stands beside its `linux.c`, and answers no to every check that is not written.
- Wine 9 names no process for an accepted socket and keeps no label, so there the hub trusts no program and serves no
  root without `windows-wine9.diff` and `WINE_TRIAL=1` (`trust/WINDOWS.md`, "To run again").
- The hub's root must be in `%LOCALAPPDATA%`: the Mac's 0600 means nothing on Windows.
- `std.path.parent`, `join` and `file_name` split at `/` alone. A path that Windows gave takes the `_in` form with
  `std.path.host_flavor()`.

## The black-box tests

    scripts/hub-tests.sh '^TestWiredHub$'   those the pattern names, on the programs built from this checkout

`hub/*_test.go` and `hub/command` are written in Go and hold nothing of the hub: they start its programs and speak to them.
What a test needs of a running hub's insides it asks `test-hub` for on stdin, one JSON line each way (`hub/harness_test.go`).
A chat runs only those of `scripts/tests-that-stay.txt`; `./dev check --full` runs all.
`TESTS.md` names where the rest is held.

`hub/trust_doors_test.go` and `hub/hub_life_test.go` start the shipped hub by its flags, in a folder of its own: it trusts what
sits beside it. `TestTheShippedHubIsNotTheTestsHub` reads the built file and fails on `test-hub`.
`hub/old_folder_test.go` opens a folder of made-up data that the last hub in Go wrote (`hub/testdata/go-hub-folder.tar.gz`).

`hub/command` runs the `intra` command against a stand-in hub. It speaks as whoever starts it: the token is the one in the
root's own file, for a hub on 127.0.0.1 alone, and never printed. With Intra closed it reads the contract beside it.
