<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/readme/banner-dark.webp">
  <img src=".github/readme/banner-light.webp" width="100%" alt="Intra. The browser with your coding agents inside: Claude Code, Codex, OpenCode, Antigravity and 35 more. On the subs you already pay for. Open source, made in Blood.">
</picture>

<a href="https://github.com/intracomputer/intra/releases/latest"><img src=".github/readme/button.webp" height="54" alt="Download for Mac"></a>

[Website](https://intra.computer) &nbsp;·&nbsp; [The film, 81 seconds](https://film.intra.computer/intra.mp4) &nbsp;·&nbsp; [X](https://x.com/intracomputer) &nbsp;·&nbsp; [Releases](https://github.com/intracomputer/intra/releases)

You live in your browser. Your agents live in another window, signed in to nothing. Intra is one Mac app for both: your tabs, and the
coding agents you already use, working beside them.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/readme/demo-dark.webp">
  <img src=".github/readme/demo-light.webp" width="100%" alt="One job in one Intra window. Paying fails in a shop on localhost. The bug goes to Claude Code, its fix is read as a diff, the tests run, the pull request opens and the team hears of it in Slack.">
</picture>

## What you get

<table>
<tr>
<td width="44%" valign="middle">

### Your agents, on your subs

Claude Code, Codex, OpenCode, Antigravity and [35 more](#39-agents), each on the plan or the key you already have. Intra adds no bill.

One account for work and one of your own? Both fit, side by side.

</td>
<td width="56%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/readme/agents-dark.webp">
  <img src=".github/readme/agents-light.webp" width="100%" alt="Intra’s model picker, going from Claude’s models to Codex’s and OpenCode’s">
</picture>

</td>
</tr>
<tr>
<td width="44%" valign="middle">

### They can use your browser

An agent can only do what its tools let it. So give it the browser you are signed in to.

It tries the fix in your app, opens the pull request and tells the team, in tabs of its own behind yours. **Stop** and **Take over** are one press away. Banks and payment sites are locked from the start, and you can lock any other.

</td>
<td width="56%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/readme/tools-dark.webp">
  <img src=".github/readme/tools-light.webp" width="100%" alt="An agent at work in the browser: it pays in the shop, opens the pull request on GitHub and writes in Slack">
</picture>

</td>
</tr>
<tr>
<td width="44%" valign="middle">

### From the bug to the PR in one window

Read the diff, open the files, run the tests in the terminal, commit, and open the pull request. Next to the page you are fixing.

Many threads can work at once, each on a branch of its own if you like.

</td>
<td width="56%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/readme/ship-dark.webp">
  <img src=".github/readme/ship-light.webp" width="100%" alt="The diff of a fix, and the panel that commits it and opens the pull request">
</picture>

</td>
</tr>
<tr>
<td width="44%" valign="middle">

### A real browser underneath

Chromium, by way of [Helium](https://github.com/imputnet/helium), with [uBlock Origin](https://github.com/gorhill/uBlock) built in.

The sidebar is for people who miss Arc: pinned sites, folders, and your threads above your tabs. Your logins, passwords, bookmarks and history come along from the browser you use now.

</td>
<td width="56%">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/readme/web-dark.webp">
  <img src=".github/readme/web-light.webp" width="100%" alt="A news page in Intra, beside the sidebar with pinned sites, threads, bookmarks and tabs">
</picture>

</td>
</tr>
</table>

## 39 agents

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/readme/marks-dark.webp">
  <img src=".github/readme/marks-light.webp" width="100%" alt="The marks of the agents">
</picture>

<details>
<summary>All of them by name</summary>
<br>

**Claude Code, Codex, OpenCode, Antigravity**, Amp, Auggie, Autohand Code, Cline, Codebuddy Code, CodeWhale, Cursor, DeepAgents, Devin, Factory Droid, fast-agent, fx, Gajae Code, Gemini CLI, GitHub Copilot, GLM Agent, goose, Grok Build, Hermes, Hoplite, Junie, Kilo, Kimchi, Kimi Code, Kiro, MiniMax Code, Mistral Vibe, Muse Code, Oh My Pi, Pi, Qoder, Qwen Code, Stakpak, TRAE CLI and VT Code.

Intra finds the ones on your Mac, and can install others from their makers.

</details>

## Get started

1. Download the disk image from [Releases](https://github.com/intracomputer/intra/releases/latest), open it and drag Intra to
   Applications. It has to be there: Intra opens your data only from `/Applications/Intra.app`.
2. Open Intra. It offers to bring your logins, passwords, bookmarks and history from another browser (macOS asks for your
   password once, to unlock them; add extensions again from the Chrome Web Store), and shows the agents on your Mac. You can
   skip any step and find it again in Settings > About > Welcome.
3. Open a page or a project, press **Ask** and say what you want done.

**You need** a Mac with Apple Silicon and macOS 15 or later (we use it on macOS 27, and have not tried the older ones), and for the
agents an account of yours at any of them. The browser works without.

**Good to know**

- Netflix, Spotify and other protected video don’t play in it yet.
- Intra looks for a new version once a day and installs it when you quit, or at once with "Restart to update" in Settings > About,
  where you can also turn that off. Leave it on: updates carry Chromium’s security fixes.
- An agent with full access can do what you can do on your Mac. [SECURITY.md](SECURITY.md) says what Intra guards and what it does not.

## Your data

| Where, in your home folder          | What                                                                      |
| ----------------------------------- | ------------------------------------------------------------------------- |
| `.intra`                            | chats, projects, settings, themes, and the plug-ins' programs             |
| `.intra-backups`                    | copies made before a new version first opens your data                    |
| `Library/Application Support/Intra` | the browser's profile: tabs, bookmarks, history, cookies, saved passwords |

What you write to an agent goes to the provider you chose. The browser contacts the sites you open and a few addresses of
Google's. All of it is listed in [PRIVACY.md](PRIVACY.md).

## Build it

The app has two halves. This repository is the first: the window, the hub and the plug-ins, made in
[Blood](https://github.com/anomalyco/blood). The other half is the browser, a changed Chromium, whose source is a file beside each
[release](https://github.com/intracomputer/intra/releases). Building Chromium takes hours and over 100 GB, so take the browser out of a
released app. What is left takes about 5 GB, and the first time about a quarter of an hour:

```sh
# Apple's command line tools (xcode-select --install) and Node 26 or later, then the pinned Blood:
curl -fsSL https://raw.githubusercontent.com/anomalyco/blood/v0.0.19/tools/install/install.sh | sh -s -- --version 0.0.19

git clone https://github.com/intracomputer/intra && cd intra
scripts/blood.sh fetch                                      # the only step that uses the network
scripts/build-intra-bundle.sh build/bundle                  # the hub and the plug-ins
scripts/build-app.sh /Applications/Intra.app build/bundle build/Intra.app
codesign --force --deep --sign - build/Intra.app

# Your build, with a profile and a data folder of its own:
open -n build/Intra.app --args --user-data-dir="$PWD/build/profile" --intra-root="$PWD/build/data"
```

To write a plug-in, see [plugins/README.md](plugins/README.md).

## Contributing

Bugs, ideas and pull requests are welcome. [CONTRIBUTING.md](CONTRIBUTING.md) says how, and [SECURITY.md](SECURITY.md) how to report a
hole in private.

## Licence

Intra is free software under the [GNU General Public License, version 3](LICENSE), without any warranty.

It stands on the work of others: [T3 Code](https://github.com/pingdotgg/t3code), whose chat engine and rules we ported;
[Helium](https://github.com/imputnet/helium) and [Chromium](https://www.chromium.org), which are the browser;
[uBlock Origin](https://github.com/gorhill/uBlock); [arene](https://github.com/arc1hq/arene), whose design the interface follows;
[Blood](https://github.com/anomalyco/blood); and everyone else in [NOTICE](NOTICE). Thank you.
Intra is not made or endorsed by any of them, nor by the makers of the agents it runs.
