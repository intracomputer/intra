import * as NodeChildProcess from "node:child_process";
import * as NodeCrypto from "node:crypto";
import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const repo = NodePath.join(NodePath.dirname(NodeURL.fileURLToPath(import.meta.url)), "..");
const contractDir = NodePath.join(repo, "contract");
const generatedDir = NodePath.join(contractDir, "generated");
const stampFile = NodePath.join(generatedDir, ".gen-contract.hash");

const walkFiles = (dir, base) =>
  NodeFS.readdirSync(dir, { withFileTypes: true })
    .sort((a, b) => a.name.localeCompare(b.name))
    .flatMap((entry) => {
      const path = NodePath.join(dir, entry.name);
      const rel = base ? `${base}/${entry.name}` : entry.name;
      return entry.isDirectory() ? walkFiles(path, rel) : [{ rel, path }];
    });

const hashOf = (entries) => {
  const hash = NodeCrypto.createHash("sha256");
  for (const { label, bytes } of entries) {
    hash.update(label);
    hash.update("\0");
    hash.update(bytes);
    hash.update("\0");
  }
  return hash.digest("hex");
};

const routesDir = NodePath.join(contractDir, "routes");
const setNames = NodeFS.existsSync(routesDir)
  ? NodeFS.readdirSync(routesDir, { withFileTypes: true })
      .filter((entry) => entry.isDirectory())
      .map((entry) => entry.name)
      .sort((a, b) => a.localeCompare(b))
  : [];
const outputPaths = [
  ...setNames.flatMap((set) =>
    ["types.ts", "types.go", "catalogue.json", "catalogue.md"].map((name) =>
      NodePath.join(generatedDir, set, name),
    ),
  ),
  NodePath.join(generatedDir, "manifest", "types.ts"),
  NodePath.join(generatedDir, "manifest", "types.go"),
  NodePath.join(generatedDir, "sets", "sets.go"),
];

let unchanged = false;
try {
  if (NodeFS.existsSync(stampFile) && outputPaths.every((p) => NodeFS.existsSync(p))) {
    const stamp = NodeFS.readFileSync(stampFile, "utf8").trim().split("\n");
    const inputs = [
      ...walkFiles(NodePath.join(contractDir, "src"), "src"),
      { rel: "manifest.json", path: NodePath.join(contractDir, "manifest.json") },
      ...walkFiles(routesDir, "routes"),
    ];
    const inputHash = hashOf(
      inputs.map(({ rel, path }) => ({ label: rel, bytes: NodeFS.readFileSync(path) })),
    );
    const outputsHash = hashOf(
      outputPaths.map((path) => ({ label: path, bytes: NodeFS.readFileSync(path) })),
    );
    unchanged = stamp[0] === inputHash && stamp[1] === outputsHash;
  }
} catch {
  unchanged = false;
}
if (unchanged) {
  console.log("gen-contract: unchanged");
  process.exit(0);
}

const run = NodeChildProcess.spawnSync(
  process.execPath,
  [NodePath.join(contractDir, "src/bin.ts"), "gen"],
  { stdio: "inherit" },
);
process.exit(run.status ?? 1);
