import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";
const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
const LINT = NodePath.join(HERE, "story-locator-lint.mjs");
const tmp = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "story-locator-lint-"));
const file = NodePath.join(tmp, "story.json");
const run = () => NodeChildProcess.spawnSync("node", [LINT, file], { encoding: "utf8" });
let failed = 0;
const ok = (cond, label, extra = "") => {
  console.log(`${cond ? "ok" : "FAIL"} - ${label}${extra ? ` (${extra})` : ""}`);
  if (!cond) failed++;
};
try {
  NodeFS.writeFileSync(
    file,
    '{"stories":[{"name":"x","then":[{"sees":{"key":"unnamed-region"}}]}]}',
  );
  let r = run();
  ok(
    r.status === 1 && r.stderr.includes('needs "why"'),
    "key locator without why refused",
    r.stderr.trim().split("\n")[0],
  );
  NodeFS.writeFileSync(
    file,
    '{"stories":[{"name":"x","then":[{"sees":{"key":"unnamed-region","why":"the region has no role or label"}}]}]}',
  );
  r = run();
  ok(r.status === 0, "key locator with why accepted", r.stdout.trim());
  NodeFS.writeFileSync(
    file,
    '{"stories":[{"name":"x","when":[{"key":"Enter"}],"then":[{"sees":{"role":"button","label":"Save"}}]}]}',
  );
  r = run();
  ok(r.status === 0, "key actions are not locators", r.stdout.trim());
} finally {
  NodeFS.rmSync(tmp, { recursive: true, force: true });
}
console.log(
  failed
    ? `story-locator-lint.test: ${failed} failure(s)`
    : "story-locator-lint.test: all proofs pass",
);
process.exit(failed ? 1 : 0);
