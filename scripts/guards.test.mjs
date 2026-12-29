import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const { spawnSync } = NodeChildProcess;
const { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync, rmSync } = NodeFS;
const { tmpdir } = NodeOS;
const { dirname, join } = NodePath;
const { fileURLToPath } = NodeURL;

const HERE = dirname(fileURLToPath(import.meta.url));
let failures = 0;
const ok = (cond, label, extra = "") => {
  console.log(`${cond ? "ok" : "FAIL"} - ${label}${extra ? " (" + extra + ")" : ""}`);
  if (!cond) failures++;
};
const run = (script, args) =>
  spawnSync("node", [join(HERE, script), ...args], { encoding: "utf8" });

const contractTarget = join(HERE, "..", "contract", "generated", "browser", "catalogue.json");
if (!existsSync(contractTarget)) {
  run("gen-contract.mjs", []);
}
if (existsSync(contractTarget)) {
  const contractBackup = readFileSync(contractTarget);
  try {
    writeFileSync(contractTarget, '{"broken":true}\n');
    const regen = run("gen-contract.mjs", []);
    ok(
      regen.status === 0 &&
        readFileSync(contractTarget, "utf8").includes('"name": "browser.history-query"'),
      "contract generator rewrites a corrupted generated file",
      regen.stderr.trim().split("\n")[0] || regen.stdout.trim(),
    );
    const noop = run("gen-contract.mjs", []);
    ok(
      noop.status === 0 && noop.stdout.includes("unchanged"),
      "an unchanged contract is a no-op",
      noop.stdout.trim(),
    );
  } finally {
    writeFileSync(contractTarget, contractBackup);
  }
} else {
  ok(
    false,
    "contract generator rewrites a corrupted generated file",
    "no contract/generated in this checkout",
  );
}

const irisTmp = mkdtempSync(join(tmpdir(), "iris-guard-"));
try {
  const plant = (rel, src) => {
    mkdirSync(dirname(join(irisTmp, rel)), { recursive: true });
    writeFileSync(join(irisTmp, rel), src);
  };
  plant("ui/kit/ring.blood", "let ring = 0x8E90FFu32\n");
  plant("ui/shell/sel.blood", 'let wash = "#4648dc"\n');
  plant("ui/host/mac/pill.m", 'NSString *c = @"rgb(124, 120, 238)";\n');
  plant("ui/kit/theme_tests.blood", "assert was == 0x8e90ff\n");
  const bad = run("iris-guard.mjs", [`--root=${irisTmp}`]);
  ok(
    bad.status === 1 &&
      ["ring.blood:1: 0x8E90FF", "sel.blood:1: #4648dc", "pill.m:1: rgb(124, 120, 238"].every((h) =>
        bad.stdout.includes(h),
      ) &&
      !bad.stdout.includes("theme_tests.blood"),
    "iris-guard: Iris outside the theme fails, naming each file; a test may say one",
    bad.stdout.trim().split("\n").pop(),
  );
} finally {
  rmSync(irisTmp, { recursive: true, force: true });
}
const irisTree = run("iris-guard.mjs", []);
ok(
  irisTree.status === 0,
  "iris-guard: the tree keeps Iris in the theme",
  irisTree.stdout.trim().split("\n").pop(),
);

const brandTmp = mkdtempSync(join(tmpdir(), "brand-guard-"));
try {
  const plant = (rel, src) => {
    mkdirSync(dirname(join(brandTmp, rel)), { recursive: true });
    writeFileSync(join(brandTmp, rel), src);
  };
  plant("ui/screens/code/hero.blood", 'let family = "Instrument Serif"\n');
  plant("ui/screens/code/head.blood", 'kit.lockup(mut v, cx, "x")\n');
  plant("ui/screens/code/art.blood", 'let src = "${folder}/empty-art/thread.png"\n');
  plant("ui/screens/browser/sky.blood", 'kit.scene(mut v, cx, "a", .Home, w, h, 0.0)\n');
  plant("ui/shell/back.blood", 'kit.empty_art(mut v, cx, "a", .Thread) { mut v => }\n');
  plant("ui/screens/code/home.blood", 'kit.empty_art(mut v, cx, "a", .Thread) { mut v => }\n');
  plant("ui/shell/side.blood", 'kit.lockup(mut v, cx, "side-lockup")\n');
  plant(
    "ui/kit/empty_art.blood",
    'let at = hang(mut v, cx, "empty-art/a.png")\nif !cx.theme.dark { return all }\n',
  );
  const bad = run("brand-guard.mjs", [`--root=${brandTmp}`]);
  ok(
    bad.status === 1 &&
      [
        "hero.blood:1",
        "head.blood:1",
        "art.blood:1",
        "sky.blood:1",
        "shell/back.blood:1",
        "draw nothing in light",
      ].every((h) => bad.stdout.includes(h)) &&
      !bad.stdout.includes("home.blood:1") &&
      !bad.stdout.includes("side.blood:1"),
    "brand-guard: the serif, the lockup and the empty art outside their homes fail; their homes pass",
    bad.stdout.trim(),
  );
  const lit = (src) => {
    plant("ui/kit/empty_art.blood", src);
    return run("brand-guard.mjs", [`--root=${brandTmp}`]).stdout.includes("draw nothing in light");
  };
  const still = "let at = hang(mut v)\n";
  const leaves = "if !cx.theme.dark && art == .NewTab { return all }\n";
  const scene = 'if art == .Thread { return home_scene(mut v, cx, "a") }\n';
  ok(
    lit(still) && lit(`${still}${leaves}`) && !lit(`${leaves}${scene}${still}`),
    "brand-guard: the new tab draws its field in dark alone",
  );
} finally {
  rmSync(brandTmp, { recursive: true, force: true });
}
const brandTree = run("brand-guard.mjs", []);
ok(
  brandTree.status === 0,
  "brand-guard: the tree keeps the brand marks home",
  brandTree.stdout.trim().split("\n").pop(),
);

const wordTmp = mkdtempSync(join(tmpdir(), "word-guard-"));
try {
  const old = ["zer", "on"].join("");
  const plant = (rel, src) => {
    mkdirSync(dirname(join(wordTmp, rel)), { recursive: true });
    writeFileSync(join(wordTmp, rel), src);
  };
  spawnSync("git", ["init", "-q", wordTmp]);
  plant("NOTICE", `${old}: MIT\n`);
  plant("docs/history.md", `${old}\n`);
  const good = run("word-guard.mjs", [`--root=${wordTmp}`]);
  plant("hub/files_test.go", `// asks ${old.toUpperCase()}\n`);
  plant(`hub/${old}.go`, "package hub\n");
  const bad = run("word-guard.mjs", [`--root=${wordTmp}`]);
  ok(
    good.status === 0 &&
      bad.status === 1 &&
      bad.stdout.includes("hub/files_test.go:1") &&
      bad.stdout.includes(`hub/${old}.go: the file's name`) &&
      !bad.stdout.includes("NOTICE:"),
    "word-guard: the deleted engine's name in code or a file name fails; NOTICE and history pass",
    bad.stdout.trim(),
  );
  rmSync(join(wordTmp, "hub"), { recursive: true });
  plant(
    "ui/a.blood",
    '// The hub.\nlet a = "hub.lock"\nlet b = "Couldn\'t open ${hub.name(t)} now"\n',
  );
  const plain = run("word-guard.mjs", [`--root=${wordTmp}`]);
  plant("ui/b.blood", 'let a = "The hub is away"\n');
  const said = run("word-guard.mjs", [`--root=${wordTmp}`]);
  ok(
    plain.status === 0 &&
      said.status === 1 &&
      said.stdout.includes("ui/b.blood:1: The hub is away"),
    "word-guard: a sentence of the window's that says hub fails; code and file names pass",
    `${plain.stdout.trim()} | ${said.stdout.trim()}`,
  );
} finally {
  rmSync(wordTmp, { recursive: true, force: true });
}

const dataTmp = mkdtempSync(join(tmpdir(), "guards-data-"));
try {
  const clean = join(dataTmp, "generate-synthetic-profile.py");
  writeFileSync(clean, "# makes synthetic rows from measured counts only\nprint('ok')\n");
  const okRun = run("data-guard.mjs", ["--files", clean]);
  ok(okRun.status === 0, "data-guard passes a synthetic generator", okRun.stdout.trim());
  const bookmarks = join(dataTmp, "Bookmarks");
  writeFileSync(
    bookmarks,
    '{"roots":{"bookmark_bar":{"type":"folder","name":"Bar","children":[]}}}\n',
  );
  const badBookmarks = run("data-guard.mjs", ["--files", bookmarks]);
  ok(
    badBookmarks.status === 1 && badBookmarks.stderr.includes("browser-profile file name"),
    "data-guard refuses a planted Bookmarks profile file",
    badBookmarks.stderr.trim().split("\n")[0],
  );
  const history = join(dataTmp, "History");
  writeFileSync(history, Buffer.from("SQLite format 3\u0000" + "\u0000".repeat(80), "binary"));
  const badHistory = run("data-guard.mjs", ["--files", history]);
  ok(
    badHistory.status === 1 && badHistory.stderr.includes("SQLite"),
    "data-guard refuses a planted SQLite History blob",
    badHistory.stderr.trim().split("\n")[0],
  );
  const leak = join(dataTmp, "notes.txt");
  writeFileSync(
    leak,
    `source: ${process.env.HOME || "/Users/owner"}/Library/Application Support/Aside/Default\n`,
  );
  const badLeak = run("data-guard.mjs", ["--files", leak]);
  ok(
    badLeak.status === 1 && /home path|username/.test(badLeak.stderr),
    "data-guard refuses a file carrying the owner's home path",
    badLeak.stderr.trim().split("\n")[0],
  );
} finally {
  rmSync(dataTmp, { recursive: true, force: true });
}

const stagedRepo = mkdtempSync(join(tmpdir(), "guards-staged-"));
try {
  spawnSync("git", ["init", "-q"], { cwd: stagedRepo });
  writeFileSync(join(stagedRepo, "Bookmarks"), '{"roots":{}}\n');
  spawnSync("git", ["add", "Bookmarks"], { cwd: stagedRepo });
  const staged = spawnSync("node", [join(HERE, "data-guard.mjs"), "--staged"], {
    cwd: stagedRepo,
    encoding: "utf8",
  });
  ok(
    staged.status === 1 && staged.stderr.includes("browser-profile file name"),
    "data-guard --staged refuses a planted Bookmarks in a git index",
    staged.stderr.trim().split("\n")[0],
  );
} finally {
  rmSync(stagedRepo, { recursive: true, force: true });
}

const boundaryTmp = mkdtempSync(join(tmpdir(), "plugin-boundary-"));
try {
  const base = join(boundaryTmp, "baseline.json");
  writeFileSync(base, "[]\n");
  const plant = (rel, text) => {
    const file = join(boundaryTmp, rel);
    mkdirSync(dirname(file), { recursive: true });
    writeFileSync(file, text);
  };
  plant("plugins/beta/plugin.json", JSON.stringify({ name: "Beta", provides: ["beta@0"] }));
  plant(
    "plugins/beta/routes.json",
    JSON.stringify({ set: "beta", routes: [{ name: "beta.thing" }] }),
  );
  plant("plugins/gamma/plugin.json", JSON.stringify({ name: "Gamma", provides: ["gamma@0"] }));
  plant(
    "plugins/gamma/routes.json",
    JSON.stringify({ set: "gamma", routes: [{ name: "gamma.thing" }] }),
  );
  plant(
    "plugins/alpha/plugin.json",
    JSON.stringify({ name: "Alpha", uses: { routes: ["beta@0"] } }),
  );
  const alphaContract = join(boundaryTmp, "plugins/alpha/contract.json");
  writeFileSync(
    alphaContract,
    JSON.stringify({ streams: [], queries: ["beta.thing"], commands: ["data.set"] }),
  );
  const check = () => run("plugin-boundary.mjs", [`--root=${boundaryTmp}`, `--baseline=${base}`]);
  const clean = check();
  ok(
    clean.status === 0,
    "plugin-boundary passes a declared route set and a hub route",
    clean.stderr.trim() || clean.stdout.trim(),
  );
  writeFileSync(
    alphaContract,
    JSON.stringify({ streams: [], queries: ["beta.thing", "gamma.thing"], commands: [] }),
  );
  const undeclaredRoute = check();
  ok(
    undeclaredRoute.status === 1 &&
      undeclaredRoute.stderr.includes("[route] gamma.thing") &&
      undeclaredRoute.stderr.includes("not in its uses.routes or provides"),
    "plugin-boundary flags a route from a set its manifest does not use",
    undeclaredRoute.stderr.trim().split("\n")[0],
  );
  writeFileSync(
    alphaContract,
    JSON.stringify({ streams: [], queries: ["ghost.thing"], commands: [] }),
  );
  const unknownRoute = check();
  ok(
    unknownRoute.status === 1 && unknownRoute.stderr.includes("no route set defines it"),
    "plugin-boundary flags a route no set defines",
    unknownRoute.stderr.trim().split("\n")[0],
  );
  writeFileSync(
    alphaContract,
    JSON.stringify({ streams: [], queries: ["beta.thing"], commands: [] }),
  );
  plant("plugins/alpha/program/engine.blood", 'const STORE: str = "gamma/data/store"\n');
  const reasoned = {
    file: "plugins/alpha/program/engine.blood",
    rule: "data",
    name: "gamma/data/store",
  };
  writeFileSync(base, JSON.stringify([{ ...reasoned, why: "planted proof", issue: "x/y#1" }]));
  const baselined = check();
  ok(
    baselined.status === 0,
    "plugin-boundary passes a listed, reasoned exception",
    baselined.stderr.trim() || baselined.stdout.trim(),
  );
  writeFileSync(base, JSON.stringify([reasoned]));
  const unreasoned = check();
  ok(
    unreasoned.status === 2 && unreasoned.stderr.includes("{file, rule, name, why, issue}"),
    "plugin-boundary refuses an exception with no why or issue",
    unreasoned.stderr.trim().split("\n")[0],
  );
  writeFileSync(base, "[]\n");
  const foreignData = check();
  ok(
    foreignData.status === 1 &&
      foreignData.stderr.includes("[data] gamma/data/store") &&
      foreignData.stderr.includes("reads gamma's data folder"),
    "plugin-boundary flags a program reading another plug-in's data folder",
    foreignData.stderr.trim().split("\n")[0],
  );
  plant("plugins/alpha/program/engine.blood", 'fn token() -> str { read("ipc-token") }\n');
  const engineToken = check();
  ok(
    engineToken.status === 1 && engineToken.stderr.includes("[data] ipc-token"),
    "plugin-boundary flags a program reading the engine's IPC token",
    engineToken.stderr.trim().split("\n")[0],
  );
} finally {
  rmSync(boundaryTmp, { recursive: true, force: true });
}
const boundaryTree = run("plugin-boundary.mjs", [`--root=${join(HERE, "..")}`]);
ok(
  boundaryTree.status === 0,
  "plugin-boundary: the tree keeps every plug-in inside its boundary",
  boundaryTree.stdout.trim(),
);

const buildsTmp = mkdtempSync(join(tmpdir(), "browser-builds-guard-"));
try {
  spawnSync("git", ["-C", buildsTmp, "init", "-q"]);
  const variable = ["CHROMIUM", "BUILDS"].join("_");
  const folder = ["chromium", "builds"].join("-");
  const guard = () => run("browser-builds-guard.mjs", [`--root=${buildsTmp}`]).status;
  const says = (rel, text) => {
    mkdirSync(join(buildsTmp, "scripts"), { recursive: true });
    writeFileSync(join(buildsTmp, rel), text);
  };
  says("scripts/browser-builds.sh", `echo "\${${variable}:-/x/${folder}-window}"\n`);
  says("scripts/fine.sh", `export ${variable}="$builds" DIR="\${DIR:-/x}"\n`);
  ok(guard() === 0, "browser-builds-guard: the one file, and a value handed on, are fine");
  for (const [what, text] of [
    ["the folder's name", `builds=/x/${folder}/current`],
    ["a shell default", `builds="\${${variable}:-/y}"`],
    ["a Python default", `BUILDS = os.environ.get("${variable}") or "/y"`],
    ["a Python default as an argument", `BUILDS = os.environ.get("${variable}", "/y")`],
    ["a JavaScript default", `const builds = process.env.${variable} ?? "/y"`],
  ]) {
    says("scripts/other", `${text}\n`);
    ok(guard() === 1, `browser-builds-guard flags ${what}`);
  }
} finally {
  rmSync(buildsTmp, { recursive: true, force: true });
}

console.log(failures ? `\nguards.test: ${failures} failure(s)` : "\nguards.test: all proofs pass");
process.exit(failures ? 1 : 0);
