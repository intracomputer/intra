# trust: who may do what, and which code runs

Nothing outside this package reads a token's meaning (`contracts/trust_service.blood`).

A file keeps the format of the hub in Go, so the app before this one opens it again: `grants.json`, `trusted`,
`remote/devices.json`, `mcpservers.json`. What only this hub
keeps, that one leaves out when it saves: who asked for a server, its arguments and key names. A server still waiting for a value
is off in both, and there starts without it once switched on. The `doorbell.json` of an earlier app is not read and not touched.

## Every check

What must hold, where the hub in Go did it, and the test that fails without it. `doors` is `hub/trust_doors_test.go`: it starts the
hub's binary and knows only its command line, files and doors. A test marked * went
with the Go: `TESTS.md` names its twin.

### Tokens and permission

| What must hold                                                                                               | Go                               | Test                                                                             |
| ------------------------------------------------------------------------------------------------------------ | -------------------------------- | -------------------------------------------------------------------------------- |
| A token is 32 random bytes; an unknown one opens nothing                                                     | `perm` issue, Holder             | `TestTokens`*, `tokens_tests.blood`                                              |
| A plug-in calls its own sets and what its manifest lists; a dropped plug-in loses its grants                 | `perm` Allow, Settle             | `TestADeliveredPluginIsGrantedWhatItsManifestLists`                              |
| A plug-in's token is good only on this machine                                                               | `wire` May                       | `TestAPluginsTokenOpensNothingOffThisMachine`*                                   |
| An agent calls only routes marked for agents, never the hub's own sets or `data`                             | `wire` May                       | `TestMCPDoor`*                                                                   |
| A hub-only route answers nobody                                                                              | `wire` May                       | none: no route is hub-only today; `may_tests.blood`                              |
| Only the person hands out or takes back a token                                                              | `mcp` serveToken, revokeToken    | `TestMCPDoor`_, `TestBrowserRoutesAndPermissions`_                               |
| A program on this Mac is let in by its token alone: nobody asks which program it is                          | none                             | `live_tests.blood`                                                               |
| A test hub never serves his root                                                                             | `main` checkSeed                 | `TestSeedOnOwnRoot`*, `TestHubRefusesNonAppSeedOnOwnRoot`                        |
| The token of `intra mcp` ends with the connection it was asked for on, so also when it is killed             | none                             | doors `TestTheTokenOfAKilledIntraMCPEnds`                                        |
| A browser grant is minted only on this machine                                                               | `mcp` serveToken                 | `live_tests.blood`                                                               |
| A token counts in the Authorization header alone, not in a cookie or an address                              | `wire` session                   | `TestATokenCountsInTheHeaderAlone`                                               |
| Whoever has no token in the header is a stranger: no browser, lock, import or phone access                   | `browser` browserMay, `wire` May | `TestAgentSiteLocks`_, `TestPhoneIsThePersonsAlone`_                             |
| Site locks, cookie import and browser import are the person's alone                                          | `wire` May                       | `TestOnlyThePersonUnlocksASite`*                                                 |
| A plain agent has no browser; nobody off this machine has                                                    | `browser` browserMay             | `TestPhoneIsRefusedWhatHappensAtTheComputer`                                     |
| The browser's native half answers the person and the browser's provider                                      | `native` nativeMay               | `TestNativeRoutesRefuseEveryToken`, `may_tests.blood`                            |
| With the Browser package down, only the person browses                                                       | `browser` browserProviderOnly    | `TestAgentSiteLockRefusedWhenPackageIsDown`*                                     |
| Edit, phone and import routes answer only this machine, never by the peer's address                          | `localonly`, `remote` localCall  | `TestRemoteDeviceIsNotThePerson`_, `TestEditRefusesNonLoopbackAndForeignOrigin`_ |
| What says yes for the person answers a press in the browser of this hub's app alone (`may.blood`, `PRESSES`) | none                             | doors `TestAYesTakesAPressInTheBrowser`, `press_tests.blood`                     |
| The private window, and the browser's own half, answer that window alone (`router.blood`, `asks_private`)    | none                             | doors `TestThePrivateWindowAnswersTheWindowAlone`                                |
| No door hands out a plug-in's token: its program has it from the hub that starts it                          | none                             | doors `TestNoDoorHandsOutAPluginsToken`                                          |
| No plug-in says yes to an agent                                                                              | none                             | `TestNoPluginAnswersAnAgent`                                                     |
| Only the browser of this hub's app is attached as a program (`press.blood`)                                  | none                             | doors `TestOnlyTheBrowserItselfAttaches`                                         |
| A program's token comes on its input, never in its environment                                               | none                             | doors `TestAHubHandsOverAndBack`                                                 |
| A program takes calls from the hub that started it alone (`plugins/blood-sdk`, `Callers.Hub`)                | none                             | `TestAProgramTakesCallsFromItsHubAlone`                                          |
| Computer use works for the hub of the installed Intra alone                                                  | none                             | `TestComputerUseWorksForTheInstalledHubAlone`, `parent_tests.blood`              |
| Its program is there only while the person has it on                                                         | none                             | `TestTheProgramOfComputerUseIsThereOnlyWhileItIsOn`, `book_tests.blood`          |
| A grants file others could read is made his alone                                                            | `perm` load                      | doors `TestGrantsOthersCouldReadAreMadePrivate`                                  |
| A refusal is logged once, without the token                                                                  | `wire` Allow                     | doors `TestNoCredentialReachesTheLog`                                            |

### Calls made as the caller

| What must hold                                             | Go                          | Test                                       |
| ---------------------------------------------------------- | --------------------------- | ------------------------------------------ |
| A handle lives as long as its call, and is 32 random bytes | `delegation` issue, close   | `TestDelegationIsOpenOnlyWhileTheCallIs`   |
| It reaches only sets the plug-in says it uses              | `delegation` asCaller       | `TestDelegationStaysInsideTheProgramsUses` |
| It reaches only what both the program and the caller may   | `delegation` asCaller       | `TestDelegatedCallCannotExceedEitherSide`* |
| Only the program it was made for may use it                | `delegation` asCaller       | `TestForgedDelegationIsRefused`            |
| A phone's call stays a phone's                             | `delegation` asCaller       | `live_tests.blood`                         |
| The hub says who called; nothing in a call changes it      | `caller`, `programs/caller` | `TestForwardedCallsCarryTheCaller`*        |

### Phones

A phone comes over the line alone: no door of the hub listens on the network.

| What must hold                                                                                                      | Go                | Test                                                                      |
| ------------------------------------------------------------------------------------------------------------------- | ----------------- | ------------------------------------------------------------------------- |
| Without a line there is no way for a phone                                                                          | none              | `TestAHubStartsWithoutPhones`                                             |
| Only the person, at this Mac, sees the phones or removes one                                                        | `wire` May        | `may_tests.blood`, `TestPhoneIsRefusedWhatHappensAtTheComputer`           |
| Whoever is signed in to the person's account gets in, by the accounts service's grant for that key, and nobody else | none              | `phones_tests.blood`, road                                                |
| A phone's name is one line of 64 bytes without control characters                                                   | none              | `phones_tests.blood`                                                      |
| Another key of a sign-in whose phone was removed is refused                                                         | none              | `phones_tests.blood`, road                                                |
| A phone calls what the person may, but for what happens at the computer itself; a set not named there is shut       | `phone_may.blood` | `TestPhoneIsRefusedWhatHappensAtTheComputer`, `TestPhoneWorksAsThePerson` |
| A removed phone's calls are refused, and no other phone's                                                           | `devices` revoke  | `TestUnpairingEndsOnePhone`; its open line: road                          |
| A removal that can't be saved says so, the phone is out at once, and it can be tried again                          | `devices` revoke  | `phones_tests.blood`                                                      |
| A phone stays let in over a restart, and from one hub to the other                                                  | none              | doors `TestAHubHandsOverAndBack`                                          |

### The line through the relay

What each side says is in `relay/LINE.md`, with what a hostile relay, service, phone or page could do. `road` is `ui/webline/test/road.test.js`
(`scripts/line-road.sh`): the real hub, relay and accounts service, with clients that break the rules.

| What must hold                                                                                                                                                             | Test                                                                       |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------- |
| The handshake is Noise's, byte for byte                                                                                                                                    | `line_tests.blood` (the published vectors), `ui/webline/test/line.test.js` |
| Off until the person turns it on, and off ends every line at once                                                                                                          | `line_tests.blood`, road                                                   |
| It dials TLS 1.3 alone, and only a certificate this computer trusts for that name                                                                                          | road                                                                       |
| Only a key in the hub's own list is let in; an unknown one is told that and nothing else                                                                                   | road                                                                       |
| Nothing is done for a client before its first transport message opens                                                                                                      | road                                                                       |
| A key gets in the list by a grant that names it, its sign-in and this session, and has not ended (but for a program of the person's own that writes the file: SECURITY.md) | `phones_tests.blood`, road                                                 |
| The relay can make no grant: the secret comes with the lease alone                                                                                                         | accounts `accounts.test.js`, road                                          |
| What is changed, replayed, swapped or lost ends the line                                                                                                                   | `line_tests.blood` in `line`, road                                         |
| A client calls what a paired phone may, and no route more                                                                                                                  | road; `may.blood` is the only judge                                        |
| A relay or service that resets, floods, takes nothing or names a mad time ends no hub and holds none                                                                       | road, `line_tests.blood`                                                   |
| Strangers' handshakes don't keep a paired phone out                                                                                                                        | road                                                                       |
| Unpairing ends its line and all its calls at once                                                                                                                          | road                                                                       |
| Another hub that took the session is not fought, and gets nothing from a client                                                                                            | road                                                                       |
| The credential goes to the service it is from, to no redirect, no log and no file others read                                                                              | `line_tests.blood`, road                                                   |

### Other computers

A computer joins another's line with its own credential (`far_road.blood`), and is there a device like a phone. `far` is
`ui/webline/test/far.test.js`: two real hubs, the relay and the accounts service, and an agent's own way in (`scripts/line-road.sh`).

| What must hold                                                                                           | Test                        |
| -------------------------------------------------------------------------------------------------------- | --------------------------- |
| A computer's credential joins for the key it signed in with alone, a session of its account, not its own | accounts `accounts.test.js` |
| A call that says `by` is an agent's: a route marked `computers`, and only what a device and an agent may | far                         |
| A `by` that can't be read refuses the call; only a line's call has one                                   | far                         |
| An agent's chat there gets no more permission than its chat here                                         | far                         |
| No second hop; a plug-in names no computer; a route not marked `computers` goes to none                  | far                         |
| A hub that speaks another protocol is not called                                                         | `far_tests.blood`           |
| A computer of another account is not there; one that was removed is out at once; one that is off says so | far                         |
| A write is never sent again by the hub, and asked again with its key it happens once                     | far                         |

### MCP servers

| What must hold                                                                                                                       | Go                                         | Test                                                                                 |
| ------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------ | ------------------------------------------------------------------------------------ |
| No answer holds a key, token, environment value or header value                                                                      | `mcpservers` mcpView                       | `TestMCPServers`, `mcp_tests.blood`, doors `TestNoCredentialReachesTheLog`           |
| Sign-ins go to the program that runs the agents and nobody else                                                                      | `wire` May                                 | `TestNobodyElseIsHandedTheConnectedServers`*                                         |
| An agent only asks; the person applies                                                                                               | `wire` May, `mcpservers`                   | `may_tests.blood`, doors `TestAnAgentOnlyAsksAboutTheConnectedServers`               |
| A sign-in returns only with its state, and its code needs the hub's verifier                                                         | `mcpservers` callback, poll                | `TestMCPOAuthConnect`, `mcp_tests.blood`, doors `TestASignInReturnsOnlyWithItsState` |
| A refresh token is spent once; a refused one ends the sign-in, a busy server doesn't                                                 | `mcphandover` mcpRenewed                   | `TestConnectedServerSignInIsRenewed`, `mcp_tests.blood`                              |
| A request shows the command and arguments or the URL, and the names of its environment and headers; without them it can't be allowed | `mcpservers` mcpRequestView                | `mcp_tests.blood`                                                                    |
| A sign-in travels over https or to this Mac, at every step and redirect                                                              | `mcpservers` mcpDiscover, checkMcpEndpoint | `mcp_tests.blood`                                                                    |
| What a request would run is named with its values by a digest: changed since the person saw it, it waits                             | none                                       | `mcp_tests.blood`                                                                    |
| A servers file that can't be read is refused, never saved over                                                                       | `storage/mcpservers`                       | `mcp_tests.blood`                                                                    |

### Which code runs

| What must hold                                                                                                                      | Go                                               | Test                                                                       |
| ----------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------ | -------------------------------------------------------------------------- |
| Programs and libraries run only when the hub's own signer signed them; a refused one keeps its quarantine                           | `trust` admit, scan                              | `admission_tests.blood`, doors `TestAPluginWithAnUnsignedLibraryNeverRuns` |
| No node is started from a plug-in's folder: no program of ours needs one                                                            | `trust` verifyNode (there: Node.js Foundation's) | `admission_tests.blood`                                                    |
| Ad-hoc signatures only in a test hub, and in a build of one's own that is itself signed so                                          | `trust` verifyAdhoc, team                        | `admission_tests.blood`                                                    |
| A changed file is checked again, however deep it is; what one signer's hub let in, another's checks itself                          | `trust` stat, hash                               | `admission_tests.blood`, doors `TestAPluginWithAnUnsignedLibraryNeverRuns` |
| What was checked is what runs: the file is the same before and after the check, and every file is looked at, not its folder's times | `trust` admit                                    | `admission_tests.blood`                                                    |
| A hand-over starts the version's own hub it checked, by its own path                                                                | `main`, `deliver` watch                          | `watch_tests.blood`, doors `TestAHubHandsOverAndBack`                      |
| A version's name is 7 to 40 hex digits; a listed path stays in its bundle                                                           | `deliver` readVersion, readFiles                 | doors `TestABundleStaysInItsFolder`                                        |
| Runnable files are shared between versions only when their bytes match                                                              | `deliver` share                                  | `TestShareVerifiesExecutables`*                                            |
| A plug-in's routes stay in its own name and never take the hub's                                                                    | `plugsets` readPluginSet                         | `TestAPluginDeclaresItsOwnTools`                                           |
| A refused delivery leaves the one before                                                                                            | `deliver` watch                                  | `TestDeliveryWithNewHubHandsOverWithoutRefusing`*                          |
| A hand-over keeps the address, the token and the phones, forward and back, and no program is told the token                         | `main` handOver, inherited                       | doors `TestAHubHandsOverAndBack`                                           |
| One hub on a root                                                                                                                   | `wire` lockRoot (door lane)                      | `TestOneHubPerRoot`*                                                       |

### Files, and text from pages

| What must hold                                                                                  | Go                                | Test                                                                                                    |
| ----------------------------------------------------------------------------------------------- | --------------------------------- | ------------------------------------------------------------------------------------------------------- |
| Every file under the root is 0600 and every folder 0700 whatever the umask, from the first byte | each writer                       | doors `TestWhatTheHubKeepsIsThePersonsAlone`; the first byte: `Kept` (state lane) makes a new file 0600 |
| A file that can't be read is kept aside, and trusts nobody                                      | `wire` quarantineFile             | doors `TestUnreadableTrustFilesAreKeptAside`, `TestRecoverCorruptGrantsBoots`                           |
| Another site's page can't open the socket                                                       | the WebSocket library (door lane) | doors `TestTheSocketRefusesAnotherSitesPage`                                                            |
| Text from a page reaches an agent inside a fence it can't close                                 | `fence`                           | `TestMCPDoor`*; `fence_tests.blood`                                                                     |

## What a new language loses quietly

- **The hub's own signer** is the team the kernel names. On macOS 27 the kernel says "no team" of a hub `codesign` signed ad
  hoc, and doesn't flag it ad hoc. So only on that answer (ENOENT) is its file read: opened once, it must be the running
  code by its hash, flagged ad hoc and with no team in it (`peer_tests.blood`). Any other answer lets nothing in.
- **Crypto is the system's**: on the Mac, Security for random numbers, keys, signatures and certificates, Network for TLS, CryptoKit for the
  line; on Linux, OpenSSL for the line and its TLS; on Windows, CNG for the line, Schannel for its TLS, DPAPI for its secrets. Never
  `std.crypto`, `pkg/tls`. SHA-256 of a file or a token is a plain hash.
- **No random number means no token.** A failed draw fails the call.
- **One write**: `contracts.Kept.replace`. **One comparison of secrets**: `Mac.same`.
- **`std.SecureMap`** for keys from outside: tokens, handles, identities, plug-in and route names.
- **An error a stranger reads** names no path, port or token.
