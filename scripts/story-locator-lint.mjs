import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";
const { readFileSync, readdirSync, statSync } = NodeFS;
const { join, relative, dirname } = NodePath;
const ROOT = join(dirname(NodeURL.fileURLToPath(import.meta.url)), "..");
const LOC = new Set([
  "role",
  "label",
  "text",
  "within",
  "in",
  "nth",
  "key",
  "disabled",
  "selected",
  "why",
]);
const LOC_KEYS = new Set([
  "press",
  "sees",
  "doesntSee",
  "within",
  "into",
  "at",
  "to",
  "drag",
  "pointer",
  "wheel",
]);
export function main(argv = process.argv.slice(2)) {
  const problems = [];
  const walk = (v, file, path, inLoc) => {
    if (Array.isArray(v)) {
      v.forEach((x, i) => walk(x, file, `${path}[${i}]`, inLoc));
      return;
    }
    if (!v || typeof v !== "object") return;
    if (inLoc && "key" in v && Object.keys(v).every((k) => LOC.has(k))) {
      if (typeof v.why !== "string" || !v.why.trim()) {
        problems.push(
          `${relative(ROOT, file)}:${path}: key locator ${JSON.stringify(v.key)} needs "why" (say why the element has no role or label; prefer role+label when it has one)`,
        );
      }
    }
    for (const [k, x] of Object.entries(v)) walk(x, file, `${path}.${k}`, inLoc || LOC_KEYS.has(k));
  };
  const files = [];
  const add = (p) => {
    if (p.endsWith(".json")) {
      files.push(p);
      return;
    }
    if (!statSync(p).isDirectory()) return;
    for (const e of readdirSync(p)) add(join(p, e));
  };
  const args = argv;
  if (args.length) for (const a of args) add(NodePath.resolve(a));
  else {
    const plugins = join(ROOT, "plugins");
    const seen = new Set();
    const visit = (dir, depth) => {
      let entries;
      try {
        entries = readdirSync(dir, { withFileTypes: true });
      } catch {
        return;
      }
      for (const e of entries) {
        if (!e.isDirectory() || e.name === "node_modules") continue;
        const d = join(dir, e.name);
        if (e.name === "house") {
          const s = join(d, "stories");
          try {
            for (const f of readdirSync(s))
              if (f.endsWith(".json")) {
                const p = join(s, f);
                if (!seen.has(p)) {
                  seen.add(p);
                  files.push(p);
                }
              }
          } catch {}
        }
        if (depth < 2) visit(d, depth + 1);
      }
    };
    visit(plugins, 0);
  }
  for (const f of files) {
    let j;
    try {
      j = JSON.parse(readFileSync(f, "utf8"));
    } catch (e) {
      problems.push(`${relative(ROOT, f)}: ${e.message}`);
      continue;
    }
    for (const s of j.stories || [])
      for (const k of ["when", "then", "and"])
        walk(s[k], f, `story ${JSON.stringify(s.name)}.${k}`, false);
  }
  if (problems.length) {
    for (const p of problems) console.error(`story-locator-lint: ${p}`);
    console.error(`story-locator-lint: FAIL ${problems.length} key locator(s) missing a reason`);
    return 1;
  }
  console.log(`story-locator-lint: ok (${files.length} story files)`);
}
const isMain =
  process.argv[1] &&
  NodePath.resolve(process.argv[1]) === NodePath.resolve(NodeURL.fileURLToPath(import.meta.url));
if (isMain) process.exit(main());
