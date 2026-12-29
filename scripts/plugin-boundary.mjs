import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const { existsSync, readFileSync, readdirSync } = NodeFS;
const { dirname, join, relative, resolve, sep } = NodePath;

// external: hub/blood/programs/uses.blood HUB_SETS: the route sets no plug-in's program serves (the hub's own, and the browser's native half).
const HUB_SETS = ["browser-native", "data", "hub", "page", "panels", "perf", "storage", "theme"];
const SOURCE = /\.(?:blood|ts|mjs)$/;
const SKIP = new Set(["node_modules", "house", "test", "tests"]);

const lineStarts = (text) => {
  const starts = [0];
  for (let i = 0; i < text.length; i++) if (text[i] === "\n") starts.push(i + 1);
  return starts;
};
const lineOf = (starts, idx) => {
  let lo = 0,
    hi = starts.length - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (starts[mid] <= idx) lo = mid;
    else hi = mid - 1;
  }
  return lo + 1;
};
const lineOfText = (text, needle) => {
  const index = text.indexOf(`"${needle}"`);
  return index < 0 ? 1 : lineOf(lineStarts(text), index);
};
const literalsOf = (text) => {
  const found = [];
  for (const m of text.matchAll(/(['"])([^'"\n]+)\1/g)) found.push(m[2]);
  return found;
};
const jsonOf = (file) => {
  try {
    return { value: JSON.parse(readFileSync(file, "utf8")) };
  } catch (e) {
    return { error: `${file}: ${e.message}` };
  }
};
const sortedEntries = (dir) =>
  readdirSync(dir, { withFileTypes: true }).sort((a, b) =>
    a.name < b.name ? -1 : a.name > b.name ? 1 : 0,
  );
const relOf = (root, file) => relative(root, file).split(sep).join("/");

function pluginRoots(root) {
  const out = [];
  const walk = (dir) => {
    let entries;
    try {
      entries = sortedEntries(dir);
    } catch {
      return;
    }
    if (entries.some((e) => e.isFile() && e.name === "plugin.json")) out.push(dir);
    for (const e of entries) {
      if (e.isDirectory() && !SKIP.has(e.name)) walk(join(dir, e.name));
    }
  };
  for (const area of ["plugins", "providers"]) {
    const dir = join(root, area);
    if (existsSync(dir)) walk(dir);
  }
  return out.sort();
}

function filesUnder(root, dir, roots) {
  const out = [];
  const nested = roots.filter((r) => r !== root && r.startsWith(root + sep));
  const walk = (at) => {
    let entries;
    try {
      entries = sortedEntries(at);
    } catch {
      return;
    }
    for (const e of entries) {
      const file = join(at, e.name);
      if (e.isDirectory()) {
        if (!SKIP.has(e.name) && !nested.includes(file)) walk(file);
      } else if (e.isFile() && SOURCE.test(e.name)) out.push(file);
    }
  };
  walk(dir);
  return out;
}

function routeSets(root, roots) {
  const map = new Map();
  const add = (name, set) => {
    if (typeof name !== "string" || typeof set !== "string" || !name || !set) return;
    if (!map.has(name)) map.set(name, new Set());
    map.get(name).add(set);
  };
  const routes = join(root, "contract", "routes");
  if (existsSync(routes)) {
    for (const e of sortedEntries(routes)) {
      if (!e.isDirectory()) continue;
      const dir = join(routes, e.name);
      for (const f of sortedEntries(dir)) {
        if (!f.isFile() || !f.name.endsWith(".json")) continue;
        const { value } = jsonOf(join(dir, f.name));
        if (value) add(value.name, e.name);
      }
    }
  }
  for (const other of roots) {
    const file = join(other, "routes.json");
    if (!existsSync(file)) continue;
    const { value } = jsonOf(file);
    if (!value) continue;
    for (const route of value.routes ?? []) add(route?.name, value.set);
  }
  return map;
}

function loadBaseline(file) {
  if (!existsSync(file)) return new Map();
  const raw = JSON.parse(readFileSync(file, "utf8"));
  if (!Array.isArray(raw)) throw new Error(`${file}: the baseline is a JSON array`);
  const map = new Map();
  for (const entry of raw) {
    if (!entry?.file || !entry?.rule || !entry?.name || !entry?.why || !entry?.issue)
      throw new Error(`${file}: each exception is {file, rule, name, why, issue}`);
    map.set(`${entry.file}|${entry.rule}|${entry.name}`, entry);
  }
  return map;
}

export function main(argv = process.argv.slice(2)) {
  let root = "";
  let baseline = "";
  for (const arg of argv) {
    if (arg === "--") continue;
    if (arg.startsWith("--root=")) root = arg.slice("--root=".length);
    else if (arg.startsWith("--baseline=")) baseline = arg.slice("--baseline=".length);
    else {
      console.error(`plugin-boundary: unknown argument ${arg}`);
      return 2;
    }
  }
  const ROOT = resolve(root || process.cwd());
  const baselineFile = baseline
    ? resolve(baseline)
    : join(dirname(NodeURL.fileURLToPath(import.meta.url)), "plugin-boundary.baseline.json");
  let exceptions;
  try {
    exceptions = loadBaseline(baselineFile);
  } catch (e) {
    console.error(`plugin-boundary: ${e.message}`);
    return 2;
  }

  const roots = pluginRoots(ROOT);
  const sets = routeSets(ROOT, roots);
  const pluginIds = new Set(roots.map((root) => NodePath.basename(root)));
  const problems = [];
  const counts = { files: 0, routes: 0 };

  for (const plugin of roots) {
    const pluginRel = relOf(ROOT, plugin);
    const problem = (rule, file, line, name, detail) => {
      problems.push({ file: relOf(ROOT, file), line, rule, name, detail, pluginRel });
    };
    const manifestPath = join(plugin, "plugin.json");
    const manifest = jsonOf(manifestPath);
    if (manifest.error) {
      problem("manifest", manifestPath, 1, "plugin.json", manifest.error);
      continue;
    }
    const m = manifest.value ?? {};
    const uses = m.uses ?? {};
    const allowed = new Set(HUB_SETS);
    for (const entry of [...(uses.routes ?? []), ...(uses.optional ?? [])])
      allowed.add(String(entry).split("@")[0]);
    for (const entry of m.provides ?? []) allowed.add(String(entry).split("@")[0]);

    const checkRoute = (file, text, name, what) => {
      counts.routes++;
      const line = lineOfText(text, name);
      const known = sets.get(name);
      if (!known || !known.size) {
        if (HUB_SETS.includes(String(name).split(".")[0])) return;
        problem("route", file, line, name, `${what} calls "${name}" and no route set defines it`);
        return;
      }
      if ([...known].some((set) => allowed.has(set))) return;
      problem(
        "route",
        file,
        line,
        name,
        `${what} calls "${name}" (set ${[...known].sort().join("/")}), not in its uses.routes or provides`,
      );
    };

    const contractPath = join(plugin, "contract.json");
    if (existsSync(contractPath)) {
      const contract = jsonOf(contractPath);
      if (contract.error) problem("contract", contractPath, 1, "contract.json", contract.error);
      else {
        const text = readFileSync(contractPath, "utf8");
        for (const kind of ["streams", "queries", "commands"])
          for (const name of contract.value?.[kind] ?? [])
            checkRoute(contractPath, text, name, `contract.json (${kind})`);
      }
    }

    const ownRoutes = join(plugin, "routes.json");
    if (existsSync(ownRoutes)) {
      const declared = jsonOf(ownRoutes);
      if (declared.error) problem("routes", ownRoutes, 1, "routes.json", declared.error);
      else {
        const text = readFileSync(ownRoutes, "utf8");
        for (const route of declared.value?.routes ?? [])
          checkRoute(ownRoutes, text, route?.name, "routes.json");
      }
    }

    const ownId = NodePath.basename(plugin);
    const files = filesUnder(plugin, plugin, roots).filter(
      (file) => !/(?:_tests\.blood|\.(?:test|spec)\.[^/]+)$/.test(file),
    );
    for (const file of files) {
      counts.files++;
      const text = readFileSync(file, "utf8");
      for (const literal of literalsOf(text)) {
        const line = lineOfText(text, literal);
        if (literal === "ipc-token" || literal.endsWith("/ipc-token")) {
          problem(
            "data",
            file,
            line,
            literal,
            "reads the engine's IPC token; only the providers program that owns the engine may",
          );
          continue;
        }
        for (const id of pluginIds) {
          if (id === ownId) continue;
          const other = new RegExp(
            `(?:^|/)${id.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}/data(?:$|/)`,
          );
          if (other.test(literal)) {
            problem(
              "data",
              file,
              line,
              literal,
              `reads ${id}'s data folder; a program reads only its own INTRA_DATA (docs/SPEC-PLUGINS.md)`,
            );
            break;
          }
        }
      }
    }
  }

  const open = problems.filter((p) => !exceptions.has(`${p.file}|${p.rule}|${p.name}`));
  if (open.length) {
    for (const p of open)
      console.error(
        `plugin-boundary: refused — ${p.file}:${p.line}: [${p.rule}] ${p.name}: ${p.detail}`,
      );
    console.error(
      "plugin-boundary: a plug-in reaches only its own data and a declared route set (docs/SPEC-PLUGINS.md; plugins/README.md). Declare the use in plugin.json, or list a reasoned exception in scripts/plugin-boundary.baseline.json.",
    );
    return 1;
  }
  console.log(
    `plugin-boundary: ok (${roots.length} plug-ins, ${counts.files} files, ${counts.routes} routes, ${exceptions.size} exception(s))`,
  );
  return 0;
}

const isMain =
  process.argv[1] &&
  NodePath.resolve(process.argv[1]) === NodePath.resolve(NodeURL.fileURLToPath(import.meta.url));
if (isMain) process.exit(main());
