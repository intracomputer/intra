import { spawnSync } from "node:child_process";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";
import { main as addressGuard } from "./address-guard.mjs";
import { main as brandGuard } from "./brand-guard.mjs";
import { main as browserBuilds } from "./browser-builds-guard.mjs";
import { main as dataGuard } from "./data-guard.mjs";
import { main as featureMap } from "./feature-map-check.mjs";
import { main as irisGuard } from "./iris-guard.mjs";
import { main as kitGuard } from "./kit-guard.mjs";
import { main as launchGuard } from "./launch-guard.mjs";
import { main as stashGuard } from "./stash-guard.mjs";
import { main as locatorLint } from "./story-locator-lint.mjs";
import { main as storySize } from "./story-size.mjs";
import { main as pluginBoundary } from "./plugin-boundary.mjs";
import { main as wordGuard } from "./word-guard.mjs";

// busy-guard times itself, so it has a process of its own: what the guards before it leave in this one reads as its cost.
function busyGuard() {
  const script = NodeURL.fileURLToPath(new URL("./busy-guard.mjs", import.meta.url));
  return spawnSync(process.execPath, [script], { stdio: "inherit" }).status ?? 1;
}

export function runCheckGuards(touched = []) {
  const steps = [
    ["address-guard", () => addressGuard([])],
    ["brand-guard", () => brandGuard([])],
    ["iris-guard", () => irisGuard([])],
    ["kit-guard", () => kitGuard([])],
    ["story-size", () => storySize([])],
    ["story-locator-lint", () => locatorLint([])],
    ["busy-guard", busyGuard],
    ["stash-guard", () => stashGuard([])],
    ["launch-guard", () => launchGuard([])],
    ...(touched.length ? [["data-guard", () => dataGuard(touched)]] : []),
    ["browser-builds-guard", () => browserBuilds([])],
    ["word-guard", () => wordGuard([])],
    ["plugin-boundary", () => pluginBoundary([])],
    ["feature-map-check", () => featureMap([])],
  ];
  for (const [name, run] of steps) {
    const rc = run() || 0;
    if (rc !== 0) {
      console.error(`check-guards: ${name} FAIL (rc=${rc}; see above)`);
      return rc;
    }
  }
  return 0;
}

const isMain =
  process.argv[1] &&
  NodePath.resolve(process.argv[1]) === NodePath.resolve(NodeURL.fileURLToPath(import.meta.url));
if (isMain) {
  const files = process.argv.slice(2).filter((a) => a !== "--");
  process.exit(runCheckGuards(files));
}
