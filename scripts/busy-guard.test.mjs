import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";
import { checkBusy } from "./busy-guard.mjs";

const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
const GUARD = NodePath.join(HERE, "busy-guard.mjs");
let failed = 0;
const ok = (cond, label, extra = "") => {
  console.log(`${cond ? "ok" : "FAIL"} - ${label}${extra ? ` (${extra})` : ""}`);
  if (!cond) failed++;
};
const run = (args) => NodeChildProcess.spawnSync("node", [GUARD, ...args], { encoding: "utf8" });
const real = run([]);
ok(real.status === 0, "real tree passes", real.stdout.trim() || real.stderr.trim());

const tmp = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "busy-guard-"));
try {
  const cases = [
    [
      "scripts/dev-serve.sh",
      "  for i in {1..$nload}; do python3 -I -c 'while " +
        "True: pass' >/dev/null 2>&1 & loadpids+=($!); done\n",
      "busy-loop",
    ],
    ["scripts/load.sh", "while " + ":; do :; done\n", "busy-loop"],
    ["ui/host/try/load.sh", "yes " + "> /dev/null &\n", "CPU burner"],
    ["scripts/stress-load.sh", "stress " + "--cpu 4\n", "stress"],
    ["dev", 'slot_helper="$repo/scripts/dev-' + 'slot.py"\n', "slot queue"],
    ["scripts/gate.py", 'if line.startswith("Pages ' + 'free:"):\n', "free-memory"],
  ];
  for (const [rel, body, needle] of cases) {
    const full = NodePath.join(tmp, rel);
    NodeFS.mkdirSync(NodePath.dirname(full), { recursive: true });
    NodeFS.writeFileSync(full, body);
    const r = run([`--root=${tmp}`, `--files=${rel}`]);
    ok(
      r.status === 1 && r.stderr.includes(needle),
      `planted CPU burner in ${rel} fails`,
      r.stderr.trim().split("\n")[0],
    );
  }
  NodeFS.mkdirSync(NodePath.join(tmp, "scripts"), { recursive: true });
  NodeFS.writeFileSync(
    NodePath.join(tmp, "scripts/clean.sh"),
    "# a comment about load is not a command\necho ok\n",
  );
  const clean = run([`--root=${tmp}`, "--files=scripts/clean.sh"]);
  ok(clean.status === 0, "clean script passes", clean.stdout.trim());
  NodeFS.writeFileSync(
    NodePath.join(tmp, "scripts/slow.sh"),
    ("while " + ":; do :; done\n").repeat(1500),
  );
  const slow = checkBusy({ root: tmp, files: ["scripts/slow.sh"] });
  ok(slow.ratio > 4, "a slow scan is over the 4x budget", `${slow.ratio.toFixed(1)}x`);
} finally {
  NodeFS.rmSync(tmp, { recursive: true, force: true });
}
process.exit(failed ? 1 : 0);
