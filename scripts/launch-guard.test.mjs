import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
const GUARD = NodePath.join(HERE, "launch-guard.mjs");
let failed = 0;
const ok = (cond, label, extra = "") => {
  console.log(`${cond ? "ok" : "FAIL"} - ${label}${extra ? ` (${extra})` : ""}`);
  if (!cond) failed++;
};
const run = (args) => NodeChildProcess.spawnSync("node", [GUARD, ...args], { encoding: "utf8" });
const real = run([]);
ok(real.status === 0, "real tree passes", (real.stdout + real.stderr).trim());

const MOCK = "--use-mock-keychain --password-store=basic";
const LIST = '"--use-mock-keychain", "--password-store=basic", ';
const cases = [
  [
    "the 02:23 LaunchServices launch",
    "scripts/ls.sh",
    "open -n -g -j --env HOME=$S/home -a $S/IntraLS.app --args FLAGS --intra-root=$S/root\n",
  ],
  ["open over two lines", "scripts/ls2.sh", "open -n -a $S/I.app \\\n  --args FLAGS --x\n"],
  [
    "a direct launch over several lines",
    "ui/host/try/w.sh",
    "env HOME=$R/home $APP --intra-background \\\n  --user-data-dir=$R/prof \\\n  FLAGS --intra-root=$R &\n",
  ],
  ["./dev", "dev", '  nohup "$exe" --user-data-dir="$u" FLAGS >"$log" 2>&1 &\n'],
  [
    "Python",
    "scripts/p.py",
    'P = Popen(\n    [exe, f"--user-data-dir={run}/p",\n     FLAGS"x"])\n',
  ],
  ["Node", "scripts/n.mjs", "exec(c, [\n  `--user-data-dir=${join(d, 'p')}`,\n  FLAGS'x',\n]);\n"],
];
const verdict = (rel, body) => {
  const tmp = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "launch-guard-"));
  try {
    NodeFS.mkdirSync(NodePath.dirname(NodePath.join(tmp, rel)), { recursive: true });
    NodeFS.writeFileSync(NodePath.join(tmp, rel), body);
    return run([`--root=${tmp}`]);
  } finally {
    NodeFS.rmSync(tmp, { recursive: true, force: true });
  }
};
for (const [label, rel, body] of cases) {
  const list = /\.(py|mjs)$/.test(rel);
  const bare = verdict(rel, body.replace("FLAGS", ""));
  ok(bare.status === 1 && bare.stderr.includes(rel), `${label} without the flags fails`);
  const half = verdict(
    rel,
    body.replace("FLAGS", list ? '"--use-mock-keychain", ' : "--use-mock-keychain"),
  );
  ok(half.status === 1, `${label} with one of the two flags fails`);
  const good = verdict(rel, body.replace("FLAGS", list ? LIST : MOCK));
  ok(good.status === 0, `${label} with both flags passes`, good.stderr.trim());
}
const neighbour = `a --user-data-dir=x ${MOCK}\nb --user-data-dir=y\n`;
ok(verdict("scripts/two.sh", neighbour).status === 1, "flags on the line above do not count");
const quiet = "a --user-data-dir=$R ${=INTRA_QUIET_CHROMIUM_FLAGS}\n";
ok(verdict("scripts/q.sh", quiet).status === 0, "the shared quiet flags count");

console.log(failed ? `launch-guard.test: ${failed} failed` : "launch-guard.test: all pass");
process.exit(failed ? 1 : 0);
