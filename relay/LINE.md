# The line: a hub and its clients through the relay

A phone's browser, or another computer's hub (the **client**), calls the person's **hub** through [the relay](README.md), and nobody between them can read
or change a word. The hub dials out, so nothing is opened on the person's network. This is what is inside the relay's frames;
the relay's own wire does not change.

Hub: `hub/blood/line` (handshake, frames) and `hub/blood/trust/line*.blood` (who may, the connection). Client: `ui/webline`, and in a
hub `hub/blood/trust/far*.blood`.

## Keys

- Each hub and each client has one X25519 key pair for good. The hub makes its own the first time the line is turned on; the
  client's private half is a `CryptoKey` that can't be exported.
- **The client names the hub's public key before it says anything.** The first time it is what the accounts service tells of the
  person's computers. Once that computer let it in, it is the client's own pin.
- **The hub keeps the list of clients it trusts**: the public key of each paired device, in its own `remote/devices.json`.
  A key gets in that list by the accounts service's word, once (below), and out of it by the person's at the hub.

## Handshake

`Noise_IK_25519_AESGCM_SHA256`, as [the Noise specification](https://noiseprotocol.org/noise.html) (revision 34) has it. The
client is the initiator.

**Prologue**, each part after its length in one byte: `intra.line.v1`, the relay's session id, the client's device id as the
relay names it (the hub takes it from the relay's frame, the client from its own token).

| Relay body | From   | Bytes                                                            | Payload            |
| ---------- | ------ | ---------------------------------------------------------------- | ------------------ |
| first      | client | 96: `e` 32, the static key sealed 48, the empty payload's tag 16 | none, always       |
| second     | hub    | 49: `e` 32, the payload sealed 17                                | 1 byte: the answer |
| after      | both   | one Noise transport message each, at most 65,535                 | inner frames       |

The answer: `0` this key is paired; `1` it is not. After a `1` the hub takes one thing alone, the client's `ask` (below).

- The first message can be replayed by whoever saw it, so it carries nothing, and **the hub does nothing for a client until the
  client's first transport message opens**: only the holder of the private key can have made that one. A client with nothing to say yet
  sends a `credit` of 0.
- The counters are Noise's own, from 0, one pair for each client. What is replayed, reordered, lost or changed doesn't open.
  That **ends the line**: both sides forget the keys. There is no resuming.
- The relay's frame to every client (`n` = 0) is never sent.
- A shared secret of all zeros ends the handshake. A line ends before its 2^32nd message; there is no rekey.
- There is one version and one suite. Another version is another prologue, which doesn't open.

**A line lives within one relay connection of each side.** The client begins one when the relay says that a host is there
(`welcome`, or `host` `here: true`, which is a new connection of the hub each time). The hub forgets a client's line when the
relay says it came again or left, and all of them when its own connection ends.

A body from a client that has a line is a transport message. One that doesn't open ends that line. A body of 96 bytes that is no
transport message of a line is read as a first message, which ends the line there was. While a client waits for the second
message it drops what isn't it: that is of a line before.

## Letting a phone or a computer in

**Who is signed in to the person's account gets in.** No code, and no question at the computer. The account is the key to it.

1. The client asks the accounts service for the person's computers (`GET /v1/computers`: a session and a public key each). With one it
   goes on by itself; with more the person picks. A page then joins each of the others the same way, by a line of its own.
2. It joins that session with its own public key (`POST /v1/sessions/<id>/join`) and gets, beside the relay's token, a **grant**: 40 bytes
   that say that this key is of this account, for 10 minutes.
   A computer joins with its credential instead, for the public key it signed in with and no other.
   `grant = HMAC-SHA-256(grants, "intra.accounts.v1 grant <device id> <public key> <until>") ‖ until`, the second it ends at, 8 bytes, big
   endian. The device id is as the relay names it: a page's sign-in (`web-…`), or a computer's own.
3. It makes the handshake, is answered `1`, and sends an `ask`: the grant, then what it calls itself.
4. The hub checks the grant with `grants`, a secret of 32 bytes for its session that it alone gets, with its lease. It writes the client's key
   in its list and answers `paired`. The line goes on, and the client pins the hub's key. Its window, when one is open, says in a corner that this
   phone connected, with a way to remove it; Settings > Account lists it. Anything else is an `end` that says why.

**The relay can't make a grant**, nor use one it sees: it goes inside the line, and names the key that made the handshake.

**Removing a phone** at the hub ends its line at once, with every call in it, and shuts out the sign-in it came by last, with every key of that
sign-in. It gets in again after its person signs in anew. **So a phone in other hands needs more than that**: while GitHub or Google is still
signed in on it, signing in anew takes a few presses. End those sessions too, sign out everywhere at the accounts page, and look there for a
passkey you don't know. A list the hub can't read turns the line off, since who was removed is lost with it.

## A computer as the client

A hub calls another computer of its account for its windows and its agents, over one line to each, dialled when somebody asks and
closed after 10 minutes without a call. The computer's id is its public key. The hub passes calls on and merges nothing.

- A call of a hub's own door may name a computer, `"host": "<id or name>"`, beside its `method`; a tool takes it as `computer`. Only
  a route the contract marks `computers` goes. A plug-in can't name one, and a call that came over a line can't: **there is no second hop**.
- Over the line `host` is gone, and a call for an agent carries `by`: `{"kind":"agent","thread":…,"permission":…,"plan":…}`, what the
  calling chat may do, as its own computer says (`threads.limit`). No `by`: the person. The far hub allows such a call only a route
  marked `computers`, only what a paired device **and** an agent may, and its chats get no more than `permission` and `plan`. A `by`
  it can't read refuses the call.
- **The limit goes with the chat.** What such an agent starts on the far computer counts as from the caller's, and so on
  down (who started it, subagents, forks). Below Full access, or while it plans, it changes only what came from there,
  adds no project, schedules nothing and calls no computer. Its hub also refuses it the routes the contract marks
  `fenced`: writing tasks, the theme, thread groups and pull requests. Full access the person gives that chat lifts it.
- **The protocol first.** `about.get` tells `protocol`; a hub that says another number, or none, is not called: it might not read `by`.
- **Nothing is sent twice.** A call whose answer never came is told as not known. `threads.start`, `send` and `steer` leave with an
  `idempotencyKey`, the caller's or one made for it. An agent is told it and may ask again with it: its key is its own chat's.
- A computer that is off says so, and nothing is kept for it.
- **Only the computer's own word says that it is there.** The relay still has one whose network went for up to 90 seconds. While a
  call waits on it (and for `computers.list`), after 5 seconds without a word from it the client asks `about.get` in a call of its
  own, and ends the line when nothing comes for 10 more. A handshake unanswered for 10 seconds ends it too. Nothing new goes over
  the wire, so every hub answers; a slow call keeps its time.

## Inner frames

A transport message holds one or more frames, whole: `kind` (1 byte), `call` (4, big endian), `length` (4, big endian), then that
many bytes.

| Kind | Name     | From   | `call` | Bytes                                                                              |
| ---- | -------- | ------ | ------ | ---------------------------------------------------------------------------------- |
| 1    | `part`   | both   | its    | A piece of a message; more of it comes                                             |
| 2    | `last`   | both   | its    | The rest of a message                                                              |
| 3    | `close`  | both   | its    | None. Client: stop this call. Hub: the call is over, nothing more comes            |
| 4    | `credit` | client | its, 0 | 4, big endian: so many more bytes of messages may come, for the call or (0) in all |
| 5    | `ask`    | client | 0      | The grant (40), then the name in UTF-8 (at most 256)                               |
| 6    | `paired` | hub    | 0      | None                                                                               |
| 7    | `end`    | both   | 0      | Why, in words. The line is over; the client may not begin another by itself        |

- **A call** is a number the client has not used on this line, higher than each before it. Its first message is the call as the
  hub's door reads it (`{"jsonrpc":"2.0","id":…,"method":…,"params":…}`), and there is only that one. What comes back are the
  door's own messages, untouched: events (`"method":"event"`), then a result or an error, then `close`. A `credit` or `close` for
  a call that is over is dropped: they cross on the way.
- **A big message is cut in parts.** Nothing is said of how long it will be.
- **Credit**: a call begins with 256 KiB, a line with 1 MiB; both count the bytes of `part` and `last` from the hub. With none
  left for a call the hub stops reading that call at its door, where a follower's changes fold together; the others go on. The
  client gives a call's back as its reader takes the messages, and the line's as they arrive.
- **What the client sends** has no credit: a message is at most 16 MiB, and all that is unfinished on a line together too.
- **A call whose answer never came** (the line ended first) is told as _unknown_: it may have happened. Nothing sends it again by
  itself. One that never left the client is told as not sent.

## Limits

| What                                                            | How much                      | Then                                                                  |
| --------------------------------------------------------------- | ----------------------------- | --------------------------------------------------------------------- |
| Calls open on a line                                            | 64                            | the line ends                                                         |
| Lines of a hub, paired or not                                   | 64                            | a new one is not answered                                             |
| Handshakes a hub answers to keys it doesn't know                | 20 a second, 100 at once      | not answered                                                          |
| Phones of a hub                                                 | 50                            | an `end` says to remove one there                                     |
| Sign-ins that were removed                                      | 500, the newest               | the oldest is forgotten                                               |
| Unknown clients that haven't asked yet                          | 8                             | a new one is not answered                                             |
| How long the hub waits for the `ask`                            | 10 seconds                    | the line ends                                                         |
| From the second message to the client's first transport message | 10 seconds                    | the hub forgets the keys                                              |
| What passes in a day, both ways                                 | 20 GiB, by the relay          | the line ends (4010) and goes on after midnight UTC; both ends say so |
| What each side sends the relay                                  | 90 messages, 3.5 MiB a second | it waits: the relay closes at 100 and 4 MiB                           |

A frame that makes no sense (another kind, a length past the end, a second message for a call, a number used before) ends the line.

## What a client may call

What the person may, but for what happens at the computer itself (`hub/blood/trust/phone_may.blood`), and not a route more: the hub's door gets each call as that device's, from the network
(`Who.Device`, `Entry.Remote`), and judges it in `may.blood` as before. Nothing of the line is a permission.

## The hub's connection

Off until the person turns it on (`phone.line`), which also lets this hub call the others; at our own services or those they name. TLS 1.3 by the system, with its certificates and the name checked. The hub signs
in at the accounts service by the device flow, leases the session once and renews; a fresh token goes up two minutes before
the old one ends. `ping` each 30 seconds, as the client does too: after 75 without
a word from the relay either takes the connection for broken. One that breaks is dialed again after 1, 2, 4 … 60 seconds by the hub and up to 10 by the phone, each made shorter or
longer by chance. After 4002, 4003, 4004 or a `stale_lease` it stops, and says that another hub took its place: the person turns
it on again. The credential and the private key are in the Mac's keychain; on Linux in files only their owner reads; on Windows in files
sealed for that Windows user (DPAPI).

## If one of them were hostile

| Who                                               | Can                                                                                                                                                                                                                                                                                                            | Can't                                                                                                                                                                                                             |
| ------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **The relay**, or who holds it                    | See who connects, when, how much and in what rhythm. Drop, delay, cut a line; replay a first message, which ends the line there is. Keep one of the hub's threads busy.                                                                                                                                        | Read or change a word; send a call twice; pass for the hub (it has not the key) or for a client; open an older line's record.                                                                                     |
| **The accounts service**, or who holds its secret | **Everything the person's phone can**: give a grant to a key of its own, a shell on the computer included. All of the relay's too. The computer's window says that a phone connected, and lists it until it is removed.                                                                                        | Read or change the line of a phone that has pinned its computer.                                                                                                                                                  |
| **Who gets into the account**                     | **The same**, by signing in as the person. What guards the account guards the computer: how the person signs in to it (GitHub, Google, a passkey).                                                                                                                                                             | Take over or end the session of another device.                                                                                                                                                                   |
| **Who has a stolen phone**, unlocked              | All that this phone may call, a shell on the computer included, until it is removed at the hub and can't sign in to the account again (above). What was started in such a shell goes on. With the browser's profile copied, the same from elsewhere: the key can't be exported by a page, but a disk holds it. | Read what was said before from what the relay kept: both one-time keys are gone. Pair another device by the routes for it: those are the person's, at the hub. A shell can do what a program of the person's can. |
| **A web server that serves other code**           | **Everything the client can.** The page is the client: other code calls as the person, reads what comes, and says what it likes. No handshake helps.                                                                                                                                                           | Export the private key (it can use it while the page is open). Do more at the hub than a paired device may.                                                                                                       |
| **Who takes over one joined computer**            | All that the person's phone may, on every other computer of the account it was let in to or can still join, a shell included, until it is removed there and from the account.                                                                                                                                  | Do there what happens at the computer itself.                                                                                                                                                                     |
| **Another paired client**                         | Fill the session's rate for the others, up to the relay's limits.                                                                                                                                                                                                                                              | Read or touch another's line: each has its own keys and its own door.                                                                                                                                             |
| **Who takes the hub's private key**               | Pass for the hub to its clients from then on.                                                                                                                                                                                                                                                                  | Pass for a client to the hub: its first transport message needs the client's own key. Read what was recorded before, once both ends dropped their one-time keys.                                                  |

So the page must come from a server the person trusts as much as the app, or be installed. What no handshake hides: that this
person's phone talks to this person's hub, and the sizes and times of it.

One thing is weaker than the rest: the **first** message holds the client's public key sealed for the hub's key alone. Who takes the
hub's private key later can tell from a recorded first message which device it was. Nothing else is in it.
