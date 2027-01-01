# Contributing

- **A bug:** open an issue with what you did, what you saw, the version from Settings > About and your macOS. A hole goes to [SECURITY.md](SECURITY.md) instead.
- **A feature:** open an issue before you write it. Much of it may fit a plug-in, which needs no change here ([plugins/README.md](plugins/README.md)).
- **Build it** as the [README](README.md) says. `scripts/blood.sh check ui` goes for the screens ([ui/README.md](ui/README.md)), `hub` for the hub, `plugins/<id>` for a plug-in.
- **No test comes with a change.** Use what you changed (`./dev qa up`, `./dev ui`). A test that follows the implementation is not taken; `scripts/tests-that-stay.txt` names what may be added to.
- **Fixtures are made up.** No real name, address, path, recording or token, yours or anyone's.
- **What you bring from another project** keeps its licence and gets its entry in [NOTICE](NOTICE). GPL-3.0 has to be able to take it.
- **One change, one pull request,** small, that deletes what it replaces.
- **Your work stays yours** and goes out under GPL-3.0, as the rest does. There is nothing to sign.
