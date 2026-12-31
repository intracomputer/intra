# Who is calling, on Windows

On the Mac a caller is held to its code signature; on Linux to its user id and to who owns the file (`peer.blood`,
`admission.blood`, `linux.c`). This says what stands in for each on Windows, as a second reader accepted it on 31 December
2026, what was built, and where the two differ. A second reading of the code asked for six mends, and they are in
(parts 2, 3 and 5 to 7). **The mends are read before they merge.** All of it was run under Wine alone: **none of it was run on
Windows** (`windows-prove.ps1`).

## What is trusted

The hub trusts the Windows user it runs as, and SYSTEM and the Administrators, who can read its memory anyway. It does not
trust another user of the machine, a sandboxed program (AppContainer, low integrity) or a page in a browser. The
hub's root is closed to low integrity (part 5); an AppContainer is kept out by the profile's own access lists. As on Linux,
**a program that runs as the person can do what the person's own files allow**: it can read the token in `<root>\hub` and
put a program in the hub's folders. Only signatures would change that ("Later").

## 1. The hub and a program it started (`plugins/blood-sdk`: `proof.blood`, `windows.c`; `hub/blood/door/upstream.blood`)

`std.sys.Unix` refuses on Windows (anomalyco/blood#8125). AF_UNIX without changing `std` would mean handing a socket of
our own to Blood's internal descriptor table (`std.rt.wfd_alloc_raw`, not tried), and it could not have been run here:
Wine 9.0 makes no AF_UNIX socket, and Wine's sources up to today's have no `SIO_AF_UNIX_GETPEERPID`. So **TCP on
127.0.0.1**, on the reader's terms. Each end, before one byte of a request is read:

- the kernel's table (`GetExtendedTcpTable`) names the other end's process for this pair of addresses and ports, the
  connection established: the child for the hub, the parent for the program;
- its handle is opened and held, the table is asked again and must name the same id, and the process must still run;
- it was there before the connection; same user, no AppContainer, medium integrity or more;
- both prove a 256-bit secret made for this one start: the hub says 32 random bytes, the program answers 32 of its own and
  HMAC-SHA256 (CNG) over `'P'`, both ports and both numbers; the hub answers the same over `'H'`, then its request. The
  secret goes to the child over an inherited pipe and is never sent on the socket. Compared in constant time;
- `SO_EXCLUSIVEADDRUSE` (Blood's `std.sys.Net`), port 0, backlog 8, dropped when not proven within 2 s.

A failure of any one refuses, and the hub does not ask that run again.

**The child** gets exactly: its three standard handles, and for one of Intra's programs the secret's pipe, the pipe it
tells its port through and an event that asks it to stop (`PROC_THREAD_ATTRIBUTE_HANDLE_LIST`). Their numbers, never the
secret, are in `INTRA_WIN`, which the child removes from its environment at once. It runs in a Job Object with
`KILL_ON_JOB_CLOSE`, so a hub that is killed takes the whole tree.

**What differs from the answer**

- A program reads its peer's start against "now", at the accept's turn, not against a time the kernel gave the accept.
  The hub's id is held open since the program first looked, so it can't be another process's.
- What a program sends the hub goes, as on every system, over the hub's HTTP with its token. The hub does not ask who holds
  that connection, and the program does not prove the hub there: a program whose hub died could send its token to whoever
  took the port next. So could one on the Mac.
- The hub's copy of each child's output goes through a loopback pair of its own (`loopback_pair`): std has no socket pair on
  Windows. The two ends are held to each other's ports before use.

## 2. Which program may start (`trust/windows.c`, `admission.blood`)

As accepted: a drive's path on a fixed NTFS disk, no reparse point on the way, the owner of the file and of every folder
above it this user, SYSTEM, Administrators or TrustedInstaller, and no allow entry (generic rights mapped, inherit-only
passed over, Everyone and ALL APPLICATION PACKAGES as anybody else, an unknown type refusing, no list refusing) that lets
anybody else write, append, add a file or folder, delete, change the list or the owner; and **no label below medium**
integrity on the file or a folder above it. Every `.exe` and `.dll` beside the program is held to the same.

The path is resolved once. That one path is held (opened without write or delete sharing), checked and started. A junction
or link still on it refuses. **A program that can't be held is refused and never started** (`Admission.hold` fails, where
elsewhere there is nothing to hold and it answers 0). Never a `.cmd` or `.bat`.

**What differs**

- On the volume's root, adding is let by whether or not the entry is inherited: each folder below is asked itself.
- An entry for "OWNER RIGHTS" counts as the owner's.
- A DLL in a folder under the program's (loaded by a full path) is not looked at. Windows' search does not go there.
- Only the program that is started is checked, not every program in the plug-in's folder, as on Linux and the Mac each
  executable is: Windows files have no exec bit to find them by.

## 3. An agent's CLI (`windows.c`)

A CLI that is a shim (`codex.cmd`, as npm writes it) is never run. The program the shim names is started itself (`node` and
the script, or an `.exe`), with our words after it, so `cmd.exe` never reads them. A batch file that is no shim is refused.
The CLI and the node it needs are the person's own, found on their PATH, and are **not** held to the folder check of part 2,
as on Linux, where `claude` or `codex` is whatever the PATH has.

**A search of PATH takes full folders on a drive alone** (`C:\...`): no relative one, none without a drive (`\bin`,
`C:bin`), no share. The hub, git, the agents' CLIs and the terminal's words use `intra.windows_on_path`; `windows.c` keeps
its own for a bare name and for a shim's `node`, by the same rule; the editors' list is held to it.

## 4. The person's own root

`%LOCALAPPDATA%\Intra` (where a hub goes without `--root`) and any folder named `.intra`, by name in any spelling and by
what it resolves to, are served only when `--seed` is inside `%LOCALAPPDATA%\Programs\Intra`, and never with `INTRA_WALK`.
**Nothing installs Intra there yet**; the second reader confirmed the place. Note that Chromium's per-user installs would go
to `%LOCALAPPDATA%\Intra\Application`, inside the root.

Another `--root` must be in `%LOCALAPPDATA%`, whose files other users can't read.

## 5. The root is closed to low integrity

A program of low integrity of the same user may read the person's files, the token in `<root>\hub` among them. So before the
first secret is written the hub labels its root folder medium, inherited by all in it, with no read, write or run from below
(`S:(ML;OICI;NRNWNX;;;ME)`, `SetSecurityInfo`), reads the label back, and **does not serve when it is not there**.

That the system passes the label down to what a root already holds, and that a low process is then refused, was **not seen**:
Wine does neither (`windows-prove.exe` says `skip` for the second).

## 6. A folder a caller names

git, files, terminal and the agents' projects take a drive's path alone. A share (`\\host\...`, `//host/...`) and a device
path (`\\.\`, `\\?\`) are refused before anything opens or stats them, by one function (`intra.is_local_path`,
`plugins/blood-sdk/named.blood`). A git file path with `\` or `:` is not one.

**Not covered:** a drive letter mapped to a share is a drive's path; a reserved device name inside one (`C:\x\NUL`) is not
looked for; and these name a folder or file and are not held to the function: an agent account's own folder
(`contracts/homes.blood`), `code.open-editor`, and the file lists of `git` stage, commit and grep.

## 7. A broken plug-in

Windows takes no deliveries, so a refused folder of plug-ins left no hub, and the hub ended before it said why: it ends
itself by a signal, which Windows has not, so it was killed there and then. Now the broken plug-in alone is left out (its
line in the log), and a start that fails says why and exits 1. Mac and Linux refuse the whole delivery, as before.

## 8. What stays refused

| What | Why |
| --- | --- |
| Secrets (the line's key and credential) | DPAPI was accepted and **is not written**: only the line needs it, and the line is refused |
| Letting a phone in, the line | Their crypto is Apple's and OpenSSL's; Windows would use CNG |
| Presses in the window, attaching a browser, the app's page proving itself | No window yet, and they are held to signatures |
| Installing an agent | It takes a signature check |
| A hub handing over to a newer one | Windows has no `exec` |
| Saving a file (`files.write`) | Who may read it would not be carried over |

## To run again on a real Windows

`LLVM_MINGW=<dir> hub/blood/windows-check.sh prove <out>` on a Linux machine, then `windows-prove.ps1 <out>` there. Every
line of its table rests on something Wine only imitates: the TCP table's process ids, tokens and integrity, ACLs, labels,
handle inheritance and Job Objects.

**Under Wine 9** it takes `WINE_TRIAL=1` and a server built from Wine 9's source with `hub/blood/windows-wine9.diff`, started
first (`wineserver -p`): Wine names no process for an accepted socket (fixed in Wine 10.0), and keeps no label. The trial
stands in for two calls Wine lacks or drops. Run so on 31 December 2026: **0 failed, 2 skipped**, the two it can't show (a low
process refused; a root that can't be labelled, seen by hand on the unpatched server). Its junction row passes under Wine by
refusal, as it did before the mends; only a real Windows shows a junction followed once.

## Later, when Intra's programs are signed for Windows

`WinVerifyTrust` on the peer's and the program's file, and the signer's certificate compared with the hub's own. That is
what would make Windows as strict as the Mac.
