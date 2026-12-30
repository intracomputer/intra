import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const { readFileSync, readdirSync, existsSync } = NodeFS;
const { dirname, join, relative } = NodePath;

export const DEFAULT_ROOT = join(dirname(NodeURL.fileURLToPath(import.meta.url)), "..");
const DIRS = ["ui", "plugins"];
const SKIP_DIR = new Set(["node_modules", "blood-ui", "assets", "house", "test", "tests", "try"]);
const EXT = /\.(?:blood|m|h)$/;
const ART = "ui/kit/empty_art.blood";

const RULES = [
  {
    re: /Instrument[ _-]?Serif/i,
    home: new Set(),
    fix: "Instrument Serif is for the brand's own pages and films (Brand v10 §9), never the app",
  },
  {
    re: /\blockup(?:<\w+>)?\(/,
    home: new Set(["ui/kit/marks.blood", "ui/shell/phone.blood"]),
    fix: "the lockup is the title of a phone's first screen only (ui/shell/phone.blood)",
  },
  {
    re: /empty-art\//,
    home: new Set([ART]),
    fix: "the empty art's pictures are the kit's; draw them with kit.empty_art",
  },
  {
    re: /\b(?:kit\.scene|home_scene)\(/,
    home: new Set([ART, "ui/kit/scene.blood", "ui/screens/welcome/first.blood"]),
    fix: "the Bloom stands behind the welcome and in Code's home (kit.empty_art), nowhere else",
  },
  {
    re: /\bempty_art\(/,
    where: (rel) => rel.startsWith("ui/shell/"),
    fix: "the art sits in an empty page, never behind the shell",
  },
];

export function checkBrand({ root = DEFAULT_ROOT } = {}) {
  const t0 = performance.now();
  const c0 = process.cpuUsage();
  const hits = [];
  const walk = (dir) => {
    for (const e of readdirSync(dir, { withFileTypes: true })) {
      const p = join(dir, e.name);
      if (e.isDirectory()) {
        if (!SKIP_DIR.has(e.name)) walk(p);
        continue;
      }
      if (!EXT.test(e.name)) continue;
      const rel = relative(root, p);
      const src = readFileSync(p, "utf8");
      if (!/Serif|lockup|empty.art|scene\(/i.test(src)) continue;
      const lines = src.split("\n");
      for (const r of RULES) {
        const banned = r.where ? r.where(rel) : !r.home.has(rel);
        if (!banned) continue;
        lines.forEach((l, i) => {
          if (r.re.test(l)) hits.push(`${rel}:${i + 1}: ${l.trim().slice(0, 100)} — ${r.fix}`);
        });
      }
    }
  };
  for (const d of DIRS) if (existsSync(join(root, d))) walk(join(root, d));
  if (existsSync(join(root, ART))) {
    const src = readFileSync(join(root, ART), "utf8");
    const light = src.search(/if !cx\.theme\.dark && art == \.NewTab \{ return/);
    const draws = src.search(/\b(?:hang|image_over)\(/);
    if (light < 0 || (draws >= 0 && light > draws))
      hits.push(
        `${ART}: the new tab's field must draw nothing in light (\`if !cx.theme.dark && art == .NewTab { return … }\`) before the still is drawn: it is made for a dark ground. Code's home has its Bloom in both`,
      );
  }
  const c = process.cpuUsage(c0);
  return {
    ok: hits.length === 0,
    hits,
    ms: performance.now() - t0,
    cpu: (c.user + c.system) / 1000,
  };
}

export function main(argv = process.argv.slice(2)) {
  const rootArg = argv.find((a) => a.startsWith("--root="));
  const r = checkBrand({ root: rootArg ? rootArg.slice(7) : DEFAULT_ROOT });
  for (const h of r.hits) console.log(`brand-guard: ${h}`);
  console.log(
    r.ok
      ? `brand-guard: ok, no serif in the app, and the lockup and the empty art stay in their homes (scan ${r.ms.toFixed(1)} ms, cpu ${r.cpu.toFixed(1)} ms)`
      : `brand-guard: FAIL ${r.hits.length} mark(s) outside their home (scan ${r.ms.toFixed(1)} ms, cpu ${r.cpu.toFixed(1)} ms)`,
  );
  return r.ok ? 0 : 1;
}

if (import.meta.url === NodeURL.pathToFileURL(process.argv[1] || "").href) process.exit(main());
