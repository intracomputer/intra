# The browser this hub belongs to, on Linux

On the Mac a caller is held to its code signature. Linux programs carry none, so this says what stands in for it when a
browser asks to be attached and when a press is claimed (`press.blood`, `intra_trust_browser` in `linux.c`). It is the rule
of part 9 of [`WINDOWS.md`](WINDOWS.md), asked of the Linux kernel. **Not on `main` before a second reader.**

## The rule

The hub lets one browser attach: `intra-browser` beside the bundle it was started with (`--seed`). Nothing the caller says is
taken for it; each is read from `/proc`:

- it and every folder above it can be changed by this user and root alone (`intra_trust_owned`), and so can every library
  beside it;
- the listener on the port (`/proc/net/tcp`) is the only one on that port, on 127.0.0.1, and this user's;
- exactly one process of this user holds that socket;
- that process is this user's by all four ids, in the hub's own user, mount, process and network namespaces;
- it runs that very file (device and inode) from that very path, so a copy or a hard link is another program;
- or it runs an installed browser the hub itself has seen at that path, which is how the one from before a system's update
  is still the browser. At its start and before each look the hub holds open the file at the path, only where root alone can
  change it (the file and every folder above it are root's and nobody else writes them), eight at most, the oldest let go.
  A held file's device and inode can be no other file's. What the kernel calls the running program and who owns it say
  nothing here: a file system of this user's own making (FUSE, or a mount in a user namespace) gives whatever it likes;
- it is none of the browser's children: no `--type=` anywhere in its command line, which Chromium writes over as one text
  (a line that fills 8 KiB is refused), and no process above it runs the browser or a held one;
- this hub is nowhere above it;
- its descriptor closes on exec: it made the socket, nothing handed it one;
- it is held by a `pidfd` while it is looked at, and still has that very socket at the end. When nobody holds the socket
  alone, or it changed meanwhile, it is looked at again, five times at most: between a fork and its exec two processes do.

**A press** asks the same of the caller's connection, and that the browser was started before the hub took it. It counts on
every root, the person's own too, which only a hub of the installed app serves (below). Nothing is kept from one call to the next, so a process number that is used again carries nothing over.

## The person's own root

It is `intra` in `~/.local/share` of the home the system names for this user (`getpwuid`), in that of `HOME`, or in
`XDG_DATA_HOME`, and any `.intra`, by name and by where it leads. It is served only by a hub whose bundle is in `/opt/intra`,
and never to a walk, and it is copied beside itself (`intra-backups`) before new code gets it. The package puts it there
(`packaging/linux-deb`); the packed browser, unpacked elsewhere, has a hub only on another root. Every folder above the root
must be one only this user and root can change. `mkdir` under Ubuntu's umask 002 makes one the group can, so the package's
command `intra` takes that right from this person's folders below the home before it starts the browser
(`packaging/linux-browser/pack.sh`). It leaves the home itself and what a link leads to, and there no hub starts. The hub
checks as before.

## The hub's start

The browser (`packaging/linux-browser/linux.patch`) starts the hub and reads the root only when this user and root alone can
change them, and uses the path it checked, with no link in it. It hands on no `LD_PRELOAD` and no `LD_AUDIT`.

## What stays open

- **No signature.** Whoever can write the browser's folder as this user can be the browser.
- **After an update** of the installed app, the running browser is the one from before until it is restarted, with what
  was wrong in it. It is refused, until it is restarted, by a hub started after the update (which never saw its file); so is a
  packed browser that is not root's, replaced while it runs.
- **What a program of this user can do anyway** (debugging the browser, what is loaded into it, what it is started with)
  is not stopped by any of this.
- **A symlink to the browser is the browser:** the kernel names the file it runs, not the link.
- **A program the hub started that leaves the hub's tree** (starts one and ends) is no longer seen as below it. The Mac's
  walk up the parents has the same limit.
- **A listener has no start time** in the kernel's table, so "made it itself" rests on close-on-exec, not on age.

## The differences from Windows

Windows holds the browser outside the hub's Job Objects; Linux has the walk up the parents. Windows asks for a listener older
than its port; Linux asks for close-on-exec.

## Run the attempts again

```sh
scripts/linux-hub.sh bundle <bundle>
hub/blood/trust/prove-linux.sh <bundle> <new folder>    # PROVE_PAUSE=30 to try another user meanwhile, as root
```

The attempts on the installed browser want `sudo -n`, and the FUSE one `squashfs-tools` and `squashfuse`.

The first version was run on 31 December 2026 (Ubuntu 24.04, kernel 6.18): the browser beside the bundle attached and, on a test's root, pressed. A
copy, a hard link, a child with and without `--type=`, a socket handed on, a port taken over, a program started in the hub's
terminal, another user, a folder or a library others can write, and a press on a made-up person's root were each refused. The
symlink was let in, as said above.

With the installed package (1 January 2027, Ubuntu 24.04 in a container): its hub served the person's own root and copied it
before an update. A test bundle was refused on that root, by its name, through a link, as a `.intra`, as a folder not made
yet, through `/opt/intra/../..` and as `XDG_DATA_HOME`; so was `INTRA_WALK` with the installed hub. A second user was refused
the first one's files, and the first one's hub answered "unknown token".

With a browser of root's in `/opt/intra` (1 January 2027, arm64 container), each was refused: a program of root's bound under
the browser's name in a user namespace and cloned detached; an overlay over `/opt/intra` there, its browser as it is (same
inode, another device) and changed; a FUSE image's file with every owner root, unmounted while it ran; and the browser from
before an update, by a hub started after it. Accepted, with the hub up all the time: the browser that was running when the
package was replaced, once and twice (with `dpkg` too), and the one between.
