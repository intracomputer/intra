import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
const GUARD = NodePath.join(HERE, "feature-map-check.mjs");
const REAL = NodePath.join(HERE, "..");
let failed = 0;
const ok = (cond, label, extra = "") => {
  console.log(`${cond ? "ok" : "FAIL"} - ${label}${extra ? ` (${extra})` : ""}`);
  if (!cond) failed++;
};
const run = (root) =>
  NodeChildProcess.spawnSync("node", [GUARD, `--root=${root}`], { encoding: "utf8" });

const real = run(REAL);
ok(
  real.status === 0,
  "real feature map passes",
  real.stdout.trim().split("\n")[0] || real.stderr.trim(),
);

const tmp = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "feature-map-"));
try {
  const feat = NodePath.join(tmp, ".agents/skills/intra/features");
  NodeFS.mkdirSync(feat, { recursive: true });
  const story = (rel) => {
    const p = NodePath.join(tmp, rel);
    NodeFS.mkdirSync(NodePath.dirname(p), { recursive: true });
    NodeFS.writeFileSync(p, "{}\n");
    return rel;
  };
  const good = story("plugins/browser/house/stories/good.json");
  const orphan = story("plugins/browser/house/stories/orphan.json");
  const feature = (proofLine) => `# Planted

Planted feature.

## Sub-features

- \`planted-one\` does the thing.

## How to get to it (user POV)

- ${proofLine}

## Driving it with ./dev

Preconditions:

- Fixture.

- **Go.** Run it. It works.

## Gotchas

- None.
`;
  NodeFS.writeFileSync(NodePath.join(feat, "README.md"), "# Index\n\n- [Planted](./planted.md)\n");
  NodeFS.writeFileSync(
    NodePath.join(feat, "planted.md"),
    feature("Click it — proof: `" + good + "`"),
  );
  const clean = run(tmp);
  ok(clean.status === 0, "planted good proof passes");
  ok(
    clean.stdout.includes(`warn: not referenced by any feature file: ${orphan}`),
    "unreferenced story warns by name, exit 0",
    clean.stdout
      .trim()
      .split("\n")
      .find((l) => l.includes("warn")) || "",
  );

  NodeFS.writeFileSync(
    NodePath.join(feat, "planted.md"),
    feature("Click it — proof: `plugins/browser/house/stories/does-not-exist.json`"),
  );
  const dangling = run(tmp);
  ok(
    dangling.status === 1 && dangling.stderr.includes("does-not-exist.json"),
    "planted dangling story proof fails naming it",
    dangling.stderr.trim().split("\n")[0] || "",
  );

  NodeFS.writeFileSync(NodePath.join(feat, "planted.md"), feature("Click it — proof: `a flow`"));
  const badFlow = run(tmp);
  ok(
    badFlow.status === 1 && badFlow.stderr.includes("a flow"),
    "a proof that is no story fails naming it",
    badFlow.stderr.trim().split("\n")[0] || "",
  );

  NodeFS.writeFileSync(NodePath.join(feat, "planted.md"), feature("Click it"));
  const bare = run(tmp);
  ok(
    bare.status === 1 && bare.stderr.includes("names no proof"),
    "entry point with no proof/unproven fails",
    bare.stderr.trim().split("\n")[0] || "",
  );
} finally {
  NodeFS.rmSync(tmp, { recursive: true, force: true });
}
process.exit(failed ? 1 : 0);
