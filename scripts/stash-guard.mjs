import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
const DEFAULT_ROOT = NodePath.join(HERE, "..");
export const BANNED =
  "git stash is banned here (shared across worktrees); commit to your branch instead";
const HOOKS = [".vite-hooks/pre-commit", ".vite-hooks/.vite-hooks/pre-commit"];

function readJson(root, rel, violations) {
  try {
    return JSON.parse(NodeFS.readFileSync(NodePath.join(root, rel), "utf8"));
  } catch {
    violations.push(`${rel}: unreadable or invalid JSON — restore the deny list in this file`);
    return null;
  }
}

export function checkStashConfig({ root = DEFAULT_ROOT } = {}) {
  const t0 = process.cpuUsage();
  const violations = [];
  for (const rel of HOOKS) {
    const full = NodePath.join(root, rel);
    if (!NodeFS.existsSync(full)) continue;
    const text = NodeFS.readFileSync(full, "utf8");
    for (const line of text.split("\n")) {
      if (/\bvp staged\b/.test(line) && !line.includes("--no-stash"))
        violations.push(
          `${rel}: runs vp staged without --no-stash — ${BANNED} (add --no-stash so the hook writes no backup stash)`,
        );
    }
  }
  const claude = readJson(root, ".claude/settings.json", violations);
  const claudeDeny = claude?.permissions?.deny;
  if (
    Array.isArray(claudeDeny) &&
    !claudeDeny.some((d) => typeof d === "string" && d.includes("git stash"))
  )
    violations.push(
      `.claude/settings.json: no Bash deny for git stash — add "Bash(git stash*)" (${BANNED})`,
    );
  const opencode = readJson(root, "opencode.json", violations);
  const bash = opencode?.permission?.bash;
  const denied =
    bash && typeof bash === "object"
      ? Object.entries(bash).some(([k, v]) => v === "deny" && k.includes("git stash"))
      : false;
  if (!denied)
    violations.push(
      `opencode.json: no bash deny for git stash — add "git stash*": "deny" (${BANNED})`,
    );
  const used = process.cpuUsage(t0);
  return { ok: violations.length === 0, violations, cpuMs: (used.user + used.system) / 1000 };
}

export function stashCount(repo) {
  const r = NodeChildProcess.spawnSync("git", ["-C", repo, "stash", "list"], { encoding: "utf8" });
  if (r.status !== 0) return null;
  return r.stdout.split("\n").filter(Boolean).length;
}

export function main(argv = process.argv.slice(2)) {
  let root = DEFAULT_ROOT;
  let repo;
  let mode = "config";
  let before;
  let budget = 50;
  for (const arg of argv) {
    if (arg.startsWith("--root=")) root = arg.slice(7);
    else if (arg.startsWith("--repo=")) repo = arg.slice(7);
    else if (arg === "--snapshot") mode = "snapshot";
    else if (arg.startsWith("--assert-unchanged=")) {
      mode = "assert";
      before = Number(arg.slice("--assert-unchanged=".length));
    } else if (arg.startsWith("--budget-ms=")) budget = Number(arg.slice(12));
    else {
      console.error(`stash-guard: unknown flag ${arg}`);
      return 2;
    }
  }
  repo = repo ?? root;
  if (mode === "snapshot") {
    const n = stashCount(repo);
    if (n === null) {
      console.error(`stash-guard: cannot read the stash list in ${repo}`);
      return 1;
    }
    console.log(String(n));
    return 0;
  }
  if (mode === "assert") {
    if (!Number.isInteger(before) || before < 0) {
      console.error(`stash-guard: --assert-unchanged needs a count, got ${before}`);
      return 2;
    }
    const n = stashCount(repo);
    if (n === null) {
      console.error(`stash-guard: cannot read the stash list in ${repo}`);
      return 1;
    }
    if (n > before) {
      console.error(
        `stash-guard: FAIL stash list grew during this run (${before} -> ${n}): ${BANNED}`,
      );
      return 1;
    }
    console.log(`stash-guard: ok (stash list unchanged at ${n})`);
    return 0;
  }
  const r = checkStashConfig({ root });
  if (!r.ok) {
    for (const v of r.violations) console.error(`stash-guard: ${v}`);
    console.error(`stash-guard: FAIL ${r.violations.length} stash-ban config problem(s)`);
    return 1;
  }
  if (r.cpuMs > budget) {
    console.error(
      `stash-guard: FAIL scan cpu ${r.cpuMs.toFixed(1)} ms exceeds budget ${budget} ms`,
    );
    return 1;
  }
  console.log(
    `stash-guard: ok (hook --no-stash + agent denies hold, cpu ${r.cpuMs.toFixed(1)} ms / ${budget} ms)`,
  );
  return 0;
}

const isMain =
  process.argv[1] &&
  NodePath.resolve(process.argv[1]) === NodePath.resolve(NodeURL.fileURLToPath(import.meta.url));
if (isMain) process.exit(main());
