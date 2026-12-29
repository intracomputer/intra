import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
const DEFAULT_ROOT = NodePath.join(HERE, "..");
const ROOTS = ["scripts", "ui/host", "dev"];
const BURN =
  "delete the CPU burner; never add load to the machine — slow only the app under test with taskpolicy background QoS";
const QUEUE =
  "delete the queue or cap; nothing waits for a slot — measure the slow step and make it cheaper (AGENTS.md: No queue gates)";
const BUSY = [
  { re: /\bwhile\s+True\s*:\s*pass\b/, what: "Python busy-loop CPU burner", fix: BURN },
  { re: /\bwhile\s*:\s*;\s*do\s*:\s*;\s*done\b/, what: "shell busy-loop CPU burner", fix: BURN },
  { re: /\byes\s*>\s*\/dev\/null\b/, what: "CPU burner (yes to /dev/null)", fix: BURN },
  {
    re: /\bdev-slots?\b|\bslot_(?:acquire|limits)\b|\bqueue\.fifo\b/,
    what: "machine-wide slot queue",
    fix: QUEUE,
  },
  {
    re: /Pages free:|\bgetloadavg\b|\bos\.getloadavg\b/,
    what: "free-memory or load-average gate",
    fix: QUEUE,
  },
  {
    re: /(?:^[\t ]*|[;&|(`]\s*|$\(\s*|\b(?:then|do|exec|env|nohup|time)\s+)stress(?:-ng)?(?=\s|$)/,
    what: "CPU burner (stress/stress-ng)",
    fix: BURN,
  },
];
const ALL = new RegExp(BUSY.map((b) => `(?:${b.re.source})`).join("|"), "gm");
const ROUNDS = 5;
const SKIP =
  /\.(tsbuildinfo|png|jpe?g|gif|ico|woff2?|ttf|otf|pdf|zip|gz|bz2|xz|bin|pyc|so|dylib|o|a)$/i;

function walk(dir, root, out) {
  let entries;
  try {
    entries = NodeFS.readdirSync(dir, { withFileTypes: true });
  } catch {
    return;
  }
  for (const entry of entries) {
    const full = NodePath.join(dir, entry.name);
    if (entry.isDirectory()) walk(full, root, out);
    else if (entry.isFile()) out.push(NodePath.relative(root, full));
  }
}

function reference(root, rels) {
  let lines = 0;
  for (const rel of rels) {
    if (SKIP.test(rel)) continue;
    try {
      lines += NodeFS.readFileSync(NodePath.join(root, rel), "utf8").split("\n").length;
    } catch {
      continue;
    }
  }
  return lines;
}

function cpuMsOf(fn) {
  const t0 = process.cpuUsage();
  const result = fn();
  const used = process.cpuUsage(t0);
  return { result, ms: (used.user + used.system) / 1000 };
}

export function checkBusy({ root = DEFAULT_ROOT, files } = {}) {
  const rels = files ? files.filter((f) => /^(scripts|ui\/host)\//.test(f) || f === "dev") : [];
  if (!files)
    for (const rel of ROOTS) {
      const full = NodePath.join(root, rel);
      if (NodeFS.existsSync(full) && NodeFS.statSync(full).isFile()) rels.push(rel);
      else walk(full, root, rels);
    }
  const sorted = [...new Set(rels)].sort();
  let ratio = Infinity;
  let last;
  for (let round = 0; round < ROUNDS; round++) {
    const base = cpuMsOf(() => reference(root, sorted));
    last = cpuMsOf(() => scan(root, sorted));
    ratio = Math.min(ratio, last.ms / Math.max(base.ms, 1));
  }
  return { ...last.result, cpuMs: last.ms, ratio };
}

function scan(root, rels) {
  const violations = [];
  let scanned = 0;
  for (const rel of rels) {
    if (SKIP.test(rel) || /^scripts\/busy-guard(\.test)?\.mjs$/.test(rel)) continue;
    let text;
    try {
      text = NodeFS.readFileSync(NodePath.join(root, rel), "utf8");
    } catch {
      continue;
    }
    if (text.includes("\0")) continue;
    scanned++;
    ALL.lastIndex = 0;
    let m;
    while ((m = ALL.exec(text))) {
      const lineStart = text.lastIndexOf("\n", m.index) + 1;
      const lineEnd = text.indexOf("\n", m.index);
      const line = text.slice(lineStart, lineEnd < 0 ? text.length : lineEnd);
      const trimmed = line.trimStart();
      if (!trimmed.startsWith("#") && !trimmed.startsWith("//")) {
        const hit = BUSY.find((b) => b.re.test(m[0]));
        if (hit) {
          let lineNo = 1;
          for (let i = 0; i < lineStart; i++) if (text.charCodeAt(i) === 10) lineNo++;
          violations.push({
            file: rel,
            line: lineNo,
            what: hit.what,
            fix: hit.fix,
          });
        }
      }
      if (ALL.lastIndex === m.index) ALL.lastIndex++;
    }
  }
  const unique = [...new Map(violations.map((v) => [`${v.file}:${v.line}:${v.what}`, v])).values()];
  return { ok: unique.length === 0, violations: unique, scanned };
}

export function main(argv = process.argv.slice(2)) {
  let root = DEFAULT_ROOT;
  let files;
  let budget = 4;
  for (const arg of argv) {
    if (arg.startsWith("--root=")) root = arg.slice(7);
    else if (arg.startsWith("--files=")) files = arg.slice(8).split(",").filter(Boolean);
    else if (arg.startsWith("--budget=")) budget = Number(arg.slice(9));
    else {
      console.error(`busy-guard: unknown flag ${arg}`);
      return 2;
    }
  }
  const r = checkBusy({ root, files });
  if (!r.ok) {
    for (const v of r.violations)
      console.error(`busy-guard: ${v.file}:${v.line}: ${v.what} — ${v.fix}`);
    console.error(
      `busy-guard: FAIL ${r.violations.length} CPU burner(s) or queue(s) in ./dev, scripts/ or ui/host/`,
    );
    return 1;
  }
  const cost = `${r.ratio.toFixed(1)}x a plain read of the same files, ${r.cpuMs.toFixed(1)} ms cpu`;
  if (r.ratio > budget) {
    console.error(`busy-guard: FAIL scan costs ${cost}; budget ${budget}x`);
    return 1;
  }
  console.log(`busy-guard: ok (${r.scanned} files scanned, ${cost}; budget ${budget}x)`);
}

const isMain =
  process.argv[1] &&
  NodePath.resolve(process.argv[1]) === NodePath.resolve(NodeURL.fileURLToPath(import.meta.url));
if (isMain) process.exit(main());
