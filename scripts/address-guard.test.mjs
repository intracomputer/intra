import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
const GUARD = NodePath.join(HERE, "address-guard.mjs");
let failed = 0;
const ok = (cond, label, extra = "") => {
  console.log(`${cond ? "ok" : "FAIL"} - ${label}${extra ? ` (${extra})` : ""}`);
  if (!cond) failed++;
};
const run = (args) => NodeChildProcess.spawnSync("node", [GUARD, ...args], { encoding: "utf8" });

const real = run([]);
ok(real.status === 0, "the browser screen passes", real.stderr.trim());

const tmp = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "address-guard-"));
try {
  const screen = NodePath.join(tmp, "ui/screens/browser");
  const stories = NodePath.join(tmp, "plugins/browser/house/stories");
  NodeFS.mkdirSync(screen, { recursive: true });
  NodeFS.mkdirSync(stories, { recursive: true });
  const plant = (source, url = "about:blank") => {
    NodeFS.writeFileSync(NodePath.join(screen, "calls.blood"), source);
    NodeFS.writeFileSync(
      NodePath.join(stories, "s.json"),
      JSON.stringify({ stories: [{ then: [{ sent: "browser.open", input: { url } }] }] }),
    );
    return run([tmp]).status;
  };
  const open = (fields) => `hub.browser_open(hub.BrowserOpenInput { ${fields} })`;
  const go = (fields) =>
    `hub.browser_native_navigate(hub.BrowserNativeNavigateInput { ${fields} })`;
  ok(plant(open("url: sendable(url), private: OWN")) === 0, "an open through sendable passes");
  ok(plant(go("tab, url: .Some(sendable(url))")) === 0, "a navigate through sendable passes");
  ok(plant(go("tab, kind")) === 0, "back, forward and reload send no address and pass");
  ok(plant(open("url: text.clone()")) === 1, "a direct open fails");
  ok(plant(open("private: OWN, url")) === 1, "a shorthand address fails");
  ok(plant(go("tab, kind: .Url, url: .Some(text)")) === 1, "a direct navigate fails");
  ok(plant('kit.route("browser.open", "{}")') === 1, "a call by the route's name fails");
  ok(plant("", "git") === 1, "a story expecting a bare word fails");
} finally {
  NodeFS.rmSync(tmp, { recursive: true, force: true });
}
process.exit(failed ? 1 : 0);
