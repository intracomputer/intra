import * as NodeCrypto from "node:crypto";
import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";
import type { RouteSet } from "../format.ts";
import { loadRouteSetDir, loadTypes } from "../load.ts";
import { generateCatalogue, generateCatalogueMarkdown } from "./doors.ts";
import { generateGo, generateGoSets } from "./go.ts";
import { generateTypeScript } from "./typescript.ts";

const json = (value: unknown): string => `${JSON.stringify(value, null, 2)}\n`;

const TYPE_GENERATORS: Readonly<Record<string, (set: RouteSet, source: string) => string>> = {
  "types.ts": generateTypeScript,
  "types.go": generateGo,
};

const GENERATORS: Readonly<Record<string, (set: RouteSet, source: string) => string>> = {
  ...TYPE_GENERATORS,
  "catalogue.json": (set) => json(generateCatalogue(set)),
  "catalogue.md": generateCatalogueMarkdown,
};

export const CONTRACT_DIR = NodePath.join(
  NodePath.dirname(NodeURL.fileURLToPath(import.meta.url)),
  "..",
  "..",
);
export const ROUTES_DIR = NodePath.join(CONTRACT_DIR, "routes");
const MANIFEST_FILE = NodePath.join(CONTRACT_DIR, "manifest.json");
const GENERATED_DIR = NodePath.join(CONTRACT_DIR, "generated");

export const routeSetDirs = (): string[] =>
  NodeFS.readdirSync(ROUTES_DIR, { withFileTypes: true })
    .filter((entry) => entry.isDirectory())
    .map((entry) => entry.name)
    .sort()
    .map((name) => NodePath.join(ROUTES_DIR, name));

const STAMP_FILE = NodePath.join(GENERATED_DIR, ".gen-contract.hash");

const walkFiles = (dir: string, base: string): { rel: string; path: string }[] =>
  NodeFS.readdirSync(dir, { withFileTypes: true })
    .sort((a, b) => a.name.localeCompare(b.name))
    .flatMap((entry) => {
      const path = NodePath.join(dir, entry.name);
      const rel = base ? `${base}/${entry.name}` : entry.name;
      return entry.isDirectory() ? walkFiles(path, rel) : [{ rel, path }];
    });

const hashOf = (entries: readonly { label: string; bytes: Buffer }[]): string => {
  const hash = NodeCrypto.createHash("sha256");
  for (const { label, bytes } of entries) {
    hash.update(label);
    hash.update("\0");
    hash.update(bytes);
    hash.update("\0");
  }
  return hash.digest("hex");
};

const inputFiles = (): { label: string; bytes: Buffer }[] => {
  const files = [
    ...walkFiles(NodePath.join(CONTRACT_DIR, "src"), "src"),
    { rel: "manifest.json", path: MANIFEST_FILE },
    ...walkFiles(ROUTES_DIR, "routes"),
  ];
  return files.map(({ rel, path }) => ({ label: rel, bytes: NodeFS.readFileSync(path) }));
};

const outputPaths = (setNames: readonly string[]): string[] => [
  ...setNames.flatMap((set) =>
    Object.keys(GENERATORS).map((name) => NodePath.join(GENERATED_DIR, set, name)),
  ),
  NodePath.join(GENERATED_DIR, "manifest", "types.ts"),
  NodePath.join(GENERATED_DIR, "manifest", "types.go"),
  NodePath.join(GENERATED_DIR, "sets", "sets.go"),
];

export const generateAll = (check: boolean): { written: string[]; stale: string[] } => {
  const dirs = routeSetDirs();
  const setNames = dirs.map((dir) => NodePath.basename(dir));
  const inputs = inputFiles();
  const inputHash = hashOf(inputs);
  if (!check) {
    const outputs = outputPaths(setNames);
    if (outputs.every((path) => NodeFS.existsSync(path)) && NodeFS.existsSync(STAMP_FILE)) {
      const stamp = NodeFS.readFileSync(STAMP_FILE, "utf8").trim().split("\n");
      const outputsHash = hashOf(
        outputs.map((path) => ({ label: path, bytes: NodeFS.readFileSync(path) })),
      );
      if (stamp[0] === inputHash && stamp[1] === outputsHash) return { written: [], stale: [] };
    }
  }
  const written: string[] = [];
  const stale: string[] = [];
  const sources = [
    ...dirs.map((dir) => ({
      set: loadRouteSetDir(dir),
      source: `routes/${NodePath.basename(dir)}/`,
      generators: GENERATORS,
    })),
    { set: loadTypes(MANIFEST_FILE), source: "manifest.json", generators: TYPE_GENERATORS },
  ];
  const outputs = sources.flatMap(({ set, source, generators }) =>
    Object.entries(generators).map(([name, generate]) => ({
      path: NodePath.join(GENERATED_DIR, set.set, name),
      text: () => generate(set, source),
    })),
  );
  outputs.push({
    path: NodePath.join(GENERATED_DIR, "sets", "sets.go"),
    text: () => generateGoSets(sources.map(({ set }) => set.set)),
  });
  if (!check && NodeFS.existsSync(GENERATED_DIR)) {
    const live = new Set([...setNames, "manifest", "sets"]);
    for (const entry of NodeFS.readdirSync(GENERATED_DIR, { withFileTypes: true }))
      if (entry.isDirectory() && !live.has(entry.name))
        NodeFS.rmSync(NodePath.join(GENERATED_DIR, entry.name), { recursive: true, force: true });
  }
  for (const { path, text: make } of outputs) {
    NodeFS.mkdirSync(NodePath.dirname(path), { recursive: true });
    const text = make();
    let current: string | undefined;
    try {
      current = NodeFS.readFileSync(path, "utf8");
    } catch {
      current = undefined;
    }
    if (current === text) continue;
    if (check) stale.push(path);
    else {
      NodeFS.writeFileSync(path, text);
      written.push(path);
    }
  }
  if (!check) {
    const writtenPaths = outputPaths(
      sources.map(({ set }) => set.set).filter((s) => s !== "manifest"),
    );
    NodeFS.mkdirSync(GENERATED_DIR, { recursive: true });
    NodeFS.writeFileSync(
      STAMP_FILE,
      `${inputHash}\n${hashOf(writtenPaths.map((path) => ({ label: path, bytes: NodeFS.readFileSync(path) })))}\n`,
    );
  }
  return { written, stale };
};
