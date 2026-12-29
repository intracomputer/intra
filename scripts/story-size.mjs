import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const DEFAULT_ROOT = NodePath.join(NodePath.dirname(NodeURL.fileURLToPath(import.meta.url)), "..");
const LIMIT = 3500;

export function main(argv = process.argv.slice(2)) {
  const root = argv.find((a) => a.startsWith("--root="))?.slice(7) ?? DEFAULT_ROOT;
  const listed = NodeChildProcess.spawnSync(
    "git",
    ["-C", root, "ls-files", "-z", "*/house/stories/*.json"],
    { encoding: "utf8" },
  );
  if (listed.status !== 0) {
    console.error(`story-size: git ls-files failed: ${listed.stderr}`);
    return 1;
  }
  const long = listed.stdout
    .split("\0")
    .filter((file) => file && NodeFS.existsSync(NodePath.join(root, file)))
    .map((file) => [
      file,
      NodeFS.readFileSync(NodePath.join(root, file), "utf8").split("\n").length - 1,
    ])
    .filter(([, lines]) => lines > LIMIT);
  for (const [file, lines] of long) console.error(`story-size: ${file}: ${lines} lines`);
  if (long.length) {
    console.error(
      `story-size: FAIL story data over ${LIMIT} lines: write like items once, [{"$repeat": n, "of": {"id": "t{i}"}}]`,
    );
    return 1;
  }
  console.log("story-size: ok");
  return 0;
}

if (import.meta.url === NodeURL.pathToFileURL(process.argv[1] || "").href) process.exit(main());
