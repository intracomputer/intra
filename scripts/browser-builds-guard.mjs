// Two folders of published browsers, each with a `current`, once let a deploy take an old browser (2026-12-23). So only
// browser-builds.sh names the folder, and nothing else may give CHROMIUM_BUILDS a value of its own when it is not set.
import * as NodeChildProcess from "node:child_process";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const DEFAULT_ROOT = NodePath.join(NodePath.dirname(NodeURL.fileURLToPath(import.meta.url)), "..");
const OWNER = "scripts/browser-builds.sh";
const FOLDER = ["chromium", "builds"].join("-");
// A default beside the variable, in a shell, Python and JavaScript.
const DEFAULTS = [
  "[$][{]CHROMIUM_BUILDS:?[-=]",
  "CHROMIUM_BUILDS[\"'] *,",
  "CHROMIUM_BUILDS[\"')]*[])]* +(or|[|][|]|[?][?]) ",
];

export function checkBuildsFolder({ root = DEFAULT_ROOT } = {}) {
  const r = NodeChildProcess.spawnSync(
    "git",
    ["-C", root, "grep", "--untracked", "-I", "-n", "-E", "-e", FOLDER].concat(
      DEFAULTS.flatMap((pattern) => ["-e", pattern]),
      ["--", ":!*.md", `:!${OWNER}`],
    ),
    { encoding: "utf8", maxBuffer: 1 << 28 },
  );
  if (r.status > 1 || r.error) throw new Error(`browser-builds-guard: git grep: ${r.stderr}`);
  const hits = r.stdout.split("\n").filter(Boolean);
  return { ok: hits.length === 0, hits };
}

export function main(argv) {
  const rootArg = argv.find((a) => a.startsWith("--root="));
  const r = checkBuildsFolder({ root: rootArg ? rootArg.slice(7) : DEFAULT_ROOT });
  for (const h of r.hits) console.log(`browser-builds-guard: ${h.slice(0, 200)}`);
  console.log(
    r.ok
      ? `browser-builds-guard: ok, only ${OWNER} names the folder of published browsers`
      : `browser-builds-guard: FAIL ${r.hits.length} place(s) name a folder of published browsers: ask ${OWNER}`,
  );
  return r.ok ? 0 : 1;
}

if (import.meta.url === NodeURL.pathToFileURL(process.argv[1] || "").href)
  process.exit(main(process.argv.slice(2)));
