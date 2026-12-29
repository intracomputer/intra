import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const DEFAULT_ROOT = NodePath.join(NodePath.dirname(NodeURL.fileURLToPath(import.meta.url)), "..");

const WORD = ["zer", "on"].join("");

const HISTORY = [/^NOTICE$/, /(^|\/)LICENSE[^/]*$/, /^docs\//, /^AGENTS\.md$/, /^DESIGN\.md$/];

const BUNDLED = /^ui\/assets\/mermaid\//;

const kept = (rel) => HISTORY.some((path) => path.test(rel)) || BUNDLED.test(rel);

export function checkWord({ root = DEFAULT_ROOT } = {}) {
  const git = (...args) => {
    const r = NodeChildProcess.spawnSync("git", ["-C", root, ...args], {
      encoding: "utf8",
      maxBuffer: 1 << 28,
    });
    if (r.status > 1 || r.error) throw new Error(`word-guard: git ${args[0]}: ${r.stderr}`);
    return r.stdout.split("\n").filter(Boolean);
  };
  const named = git("ls-files", "--cached", "--others", "--exclude-standard")
    .filter((rel) => rel.toLowerCase().includes(WORD) && !kept(rel))
    .filter((rel) => NodeFS.existsSync(NodePath.join(root, rel)));
  const written = git("grep", "--untracked", "-I", "-n", "-i", "-e", WORD).filter(
    (line) => !kept(line.slice(0, line.indexOf(":"))),
  );
  const hits = [...named.map((rel) => `${rel}: the file's name`), ...written];
  return { ok: hits.length === 0, hits };
}

// A person doesn't know what a hub is: what the window says, it says of Intra.
const HUB = /\b[Hh]ub\b/;
const SAID = /"((?:[^"\\]|\\.)*)"/g;

export function checkHub({ root = DEFAULT_ROOT } = {}) {
  const hits = [];
  const walk = (dir) => {
    for (const e of NodeFS.readdirSync(dir, { withFileTypes: true })) {
      const p = NodePath.join(dir, e.name);
      if (e.isDirectory()) {
        if (!NOT_SAID.has(e.name)) walk(p);
        continue;
      }
      if (!/\.blood$/.test(e.name) || /_tests\.blood$/.test(e.name)) continue;
      NodeFS.readFileSync(p, "utf8")
        .split("\n")
        .forEach((line, i) => {
          if (!HUB.test(line) || /^\s*\/\//.test(line)) return;
          for (const [, words] of line.replace(/\$\{[^}]*\}/g, "…").matchAll(SAID))
            if (/^[A-Z][^"]* /.test(words) && HUB.test(words))
              hits.push(`${NodePath.relative(root, p)}:${i + 1}: ${words.slice(0, 120)}`);
        });
    }
  };
  if (NodeFS.existsSync(NodePath.join(root, "ui"))) walk(NodePath.join(root, "ui"));
  return { ok: hits.length === 0, hits };
}
const NOT_SAID = new Set(["blood-ui", "stories", "judge", "example", "try", "assets"]);

export function main(argv) {
  const rootArg = argv.find((a) => a.startsWith("--root="));
  const root = rootArg ? rootArg.slice(7) : DEFAULT_ROOT;
  const said = checkHub({ root });
  for (const h of said.hits)
    console.log(`word-guard: ${h}: a person reads this and doesn't know what a hub is; say Intra`);
  const r = checkWord({ root });
  for (const h of r.hits) console.log(`word-guard: ${h.slice(0, 200)}`);
  console.log(
    r.ok
      ? "word-guard: ok, the old engine's name stays in NOTICE, licences and history"
      : `word-guard: FAIL ${r.hits.length} place(s) name the engine this repo deleted: say what the thing does`,
  );
  return r.ok && said.ok ? 0 : 1;
}

if (import.meta.url === NodeURL.pathToFileURL(process.argv[1] || "").href)
  process.exit(main(process.argv.slice(2)));
