import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const { readFileSync, readdirSync, existsSync } = NodeFS;
const { dirname, join, relative } = NodePath;

export const DEFAULT_ROOT = join(dirname(NodeURL.fileURLToPath(import.meta.url)), "..");
const DIRS = ["ui", "plugins"];
// The theme's own values, the kit's vendored engine, its art and icons, and other projects' code.
const SKIP_DIR = new Set([
  "node_modules",
  "blood-ui",
  "assets",
  "lexers",
  "house",
  "test",
  "tests",
]);
// The kit's art that is drawn and not kept as a picture: its flowers have colours of their own, as those in `assets` do.
const ART = new Set(["ui/kit/bloom_metal.blood"]);
// A test says what a colour came out as.
const EXT = /(?<!_tests)\.(?:blood|m|h)$/;
const HUE = [266, 300];
const CHROMA = 0.06;

const lin = (c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
export function chromaHue(r, g, b) {
  [r, g, b] = [r, g, b].map((x) => lin(x / 255));
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const A = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s;
  const B = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
  return [Math.hypot(A, B), ((Math.atan2(B, A) * 180) / Math.PI + 360) % 360];
}

const COLOUR = /(?:#|0x)([0-9a-fA-F]{6})(?![0-9a-fA-F])|rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)/g;

export function irisHits(src) {
  const out = [];
  for (const m of src.matchAll(COLOUR)) {
    let rgb;
    if (m[1]) rgb = [0, 2, 4].map((i) => parseInt(m[1].slice(i, i + 2), 16));
    else rgb = [m[2], m[3], m[4]].map(Number);
    const [c, h] = chromaHue(...rgb);
    if (c > CHROMA && h >= HUE[0] && h <= HUE[1]) {
      out.push(`${src.slice(0, m.index).split("\n").length}: ${m[0]}`);
    }
  }
  return out;
}

export function checkIris({ root = DEFAULT_ROOT } = {}) {
  const t0 = performance.now();
  const hits = [];
  const walk = (dir) => {
    for (const e of readdirSync(dir, { withFileTypes: true })) {
      const p = join(dir, e.name);
      if (e.isDirectory()) {
        if (!SKIP_DIR.has(e.name)) walk(p);
      } else if (EXT.test(e.name)) {
        const rel = relative(root, p);
        if (ART.has(rel)) continue;
        for (const h of irisHits(readFileSync(p, "utf8"))) hits.push(`${rel}:${h}`);
      }
    }
  };
  for (const d of DIRS) if (existsSync(join(root, d))) walk(join(root, d));
  return { ok: hits.length === 0, hits, ms: performance.now() - t0 };
}

export function main(argv = process.argv.slice(2)) {
  const rootArg = argv.find((a) => a.startsWith("--root="));
  const r = checkIris({ root: rootArg ? rootArg.slice(7) : DEFAULT_ROOT });
  for (const h of r.hits) console.log(`iris-guard: ${h}`);
  console.log(
    r.ok
      ? `iris-guard: ok, no Iris colour outside the theme (scan ${r.ms.toFixed(1)} ms)`
      : `iris-guard: FAIL ${r.hits.length} Iris colour(s) outside the theme (scan ${r.ms.toFixed(1)} ms): ` +
          "name the token instead, theme.color(.Prism(0)); a new Iris value goes in the theme defaults (BRAND-v10.md §2)",
  );
  return r.ok ? 0 : 1;
}

if (import.meta.url === NodeURL.pathToFileURL(process.argv[1] || "").href) process.exit(main());
