import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

export function main(argv = process.argv.slice(2)) {
  const t0 = process.hrtime.bigint();
  const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
  let root = NodePath.join(HERE, "..");
  for (const a of argv) {
    if (a.startsWith("--root=")) root = NodePath.resolve(a.slice("--root=".length));
    else {
      console.error(`feature-map: unknown argument ${a}`);
      return 2;
    }
  }
  const FEATURES = NodePath.join(root, ".agents/skills/intra/features");
  const H2S = [
    "## Sub-features",
    "## How to get to it (user POV)",
    "## Driving it with ./dev",
    "## Gotchas",
  ];
  const errors = [];
  const fail = (m) => errors.push(m);

  if (!NodeFS.existsSync(FEATURES)) {
    fail(
      `feature map missing: ${NodePath.relative(root, FEATURES)} (the intra skill's features/)`,
    );
  } else {
    const files = NodeFS.readdirSync(FEATURES)
      .filter((f) => f.endsWith(".md"))
      .sort();
    const readmeText = NodeFS.existsSync(NodePath.join(FEATURES, "README.md"))
      ? NodeFS.readFileSync(NodePath.join(FEATURES, "README.md"), "utf8")
      : "";
    if (!readmeText) fail("features/README.md missing or empty (the map's index)");
    const linked = new Set(
      [...readmeText.matchAll(/\]\(\.\/([A-Za-z0-9._-]+\.md)\)/g)].map((m) => m[1]),
    );
    for (const l of linked)
      if (!files.includes(l)) fail(`features/README.md links ./${l}, which does not exist`);
    const featureFiles = files.filter((f) => f !== "README.md");
    for (const f of featureFiles)
      if (!linked.has(f)) fail(`features/${f} is not linked from features/README.md`);

    const referenced = new Set();
    for (const f of featureFiles) {
      const text = NodeFS.readFileSync(NodePath.join(FEATURES, f), "utf8");
      const lines = text.split("\n");
      if (!lines[0]?.startsWith("# ")) fail(`features/${f}: first line must be the H1 title`);
      const h2s = lines.filter((l) => l.startsWith("## "));
      if (JSON.stringify(h2s) !== JSON.stringify(H2S))
        fail(
          `features/${f}: H2 sections must be exactly, in order: ${H2S.join(" | ")} (got: ${h2s.join(" | ") || "none"})`,
        );
      const how = text.split(H2S[1])[1]?.split(H2S[2])[0] ?? "";
      for (const line of how.split("\n").filter((l) => l.startsWith("- "))) {
        const proofs = [...line.matchAll(/proof:\s*`([^`]+)`/g)].map((m) => m[1]);
        const unproven = line.match(/unproven:\s*`#(\d+)`/);
        if (!proofs.length && !unproven)
          fail(
            `features/${f}: entry point names no proof or unproven issue: ${line.trim().slice(0, 120)}`,
          );
        for (const p of proofs) {
          if (p.endsWith(".json") || p.endsWith("_tests.blood") || /^hub\/.*_test\.go$/.test(p)) {
            referenced.add(p);
            if (!NodeFS.existsSync(NodePath.join(root, p)))
              fail(`features/${f}: proof ${p} does not exist: ${line.trim().slice(0, 120)}`);
          } else
            fail(
              `features/${f}: proof \`${p}\` is not a story (.json), a Blood test (_tests.blood) or a test of the hub (hub/*_test.go)`,
            );
        }
        if (unproven && proofs.length)
          fail(
            `features/${f}: entry point is both proven and unproven: ${line.trim().slice(0, 120)}`,
          );
      }
    }

    const orphans = [];
    const walk = (dir) => {
      if (!NodeFS.existsSync(dir)) return;
      for (const e of NodeFS.readdirSync(dir, { withFileTypes: true })) {
        const p = NodePath.join(dir, e.name);
        if (e.isDirectory()) walk(p);
        else if (e.name.endsWith(".json")) {
          const rel = NodePath.relative(root, p);
          if (!referenced.has(rel)) orphans.push(rel);
        }
      }
    };
    walk(NodePath.join(root, "plugins"));
    for (const rel of orphans.sort())
      if (rel.includes("/house/stories/"))
        console.log(`feature-map: warn: not referenced by any feature file: ${rel}`);
  }

  const cpu = Number(process.hrtime.bigint() - t0) / 1e6;
  if (errors.length) {
    for (const e of errors) console.error(`feature-map: FAIL ${e}`);
    console.error(
      `feature-map: FAIL (${errors.length} problem(s), cpu ${cpu.toFixed(1)} ms; fix the map or the proof it names)`,
    );
    return 1;
  }
  console.log(`feature-map: pass (cpu ${cpu.toFixed(1)} ms)`);
}
const isMain =
  process.argv[1] &&
  NodePath.resolve(process.argv[1]) === NodePath.resolve(NodeURL.fileURLToPath(import.meta.url));
if (isMain) process.exit(main());
