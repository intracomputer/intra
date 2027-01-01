# Security

Report a hole in private: on this repository's page, Security > Report a vulnerability
(https://github.com/intracomputer/intra/security/advisories/new). Only the maintainers see it. Please don't open a public issue
for one, and don't put real personal data in the report.

Say what an attacker needs, what they get, the version from Settings > About, and the steps. We answer there, tell you when it
is fixed, and name you in the advisory if you like. Good-faith research on your own Mac and accounts is welcome, and we will not
act against anyone for it. Only the newest release gets fixes. A hole in Chromium itself goes to
https://issues.chromium.org; tell us too if Intra is slow to bring its fix.

## What Intra guards, and what it can't

Intra is not a sandbox. Its hub, a program that runs beside the window, starts agents and terminals as you, on purpose: an agent
with full access can do all that you can do on this Mac. What it guards is who may ask the hub for something, and how far each
one gets. It does not protect you from a program that already runs as you.

| Who asks                                       | How it gets in                                                                                                                                                                                 | What it may do                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| ---------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| You, in the window or with the `intra` command | a token the hub keeps for you                                                                                                                                                                  | everything; what says yes for you to an agent, or opens a way in, takes your press in the window                                                                                                                                                                                                                                                                                                                                                        |
| An agent in a chat                             | a token of its own                                                                                                                                                                             | only the tools marked for agents; a chat it starts or writes to gets no more permission than its own, and it can't approve what a chat asks to do                                                                                                                                                                                                                                                                                                       |
| A plug-in                                      | a token of its own, on this Mac only                                                                                                                                                           | its own data and tools, and what its manifest lists                                                                                                                                                                                                                                                                                                                                                                                                     |
| A phone through the relay (`relay/LINE.md`)    | off until you turn on Settings > Account; then whoever signs in to your Intra account at my.intra.computer gets in, with no question at the Mac, which says in a corner that a phone connected | what you may, a shell and your files too, but for what happens at the Mac itself (its browser, removing a phone, installing an agent); so whoever holds the phone unlocked, or gets into that account, or into the accounts service, is you, until you remove the phone, which cuts it off at once, and it can't sign in to the account again (a lost phone may still be signed in to GitHub or Google). The relay in between reads and changes nothing |
| Whoever only reaches the port                  | nothing                                                                                                                                                                                        | nothing; the hub listens on this Mac alone                                                                                                                                                                                                                                                                                                                                                                                                              |
| A page, a file, an agent's answer              | shown in the window                                                                                                                                                                            | nothing: it is content, and what an agent reads of a page through Intra reaches it marked as a stranger's words                                                                                                                                                                                                                                                                                                                                         |

A plug-in's program runs only when it carries the signature of the hub that starts it. What the hub keeps is readable by your user alone.
The checks one by one, with the test of each: [`hub/blood/trust/README.md`](hub/blood/trust/README.md).

## Not a hole

- What an agent or a terminal with full access does as your user.
- Reading your own files, environment or logs as yourself.
- What a page does within Chromium's own rules for pages.

## A hole

One of the lines above that doesn't hold: a token that reaches further than its row, a yes nobody gave, a page or a file that
runs something or calls the hub, a plug-in's program that runs without the signature, a secret in a log or in an answer.
