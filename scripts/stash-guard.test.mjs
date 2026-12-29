import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
const GUARD = NodePath.join(HERE, "stash-guard.mjs");
let failed = 0;
const ok = (cond, label, extra = "") => {
  console.log(`${cond ? "ok" : "FAIL"} - ${label}${extra ? ` (${extra})` : ""}`);
  if (!cond) failed++;
};
const run = (args) => NodeChildProcess.spawnSync("node", [GUARD, ...args], { encoding: "utf8" });
const real = run([]);
ok(real.status === 0, "real config passes", real.stdout.trim() || real.stderr.trim());
const cpu = Number(/cpu ([\d.]+) ms/.exec(real.stdout)?.[1] ?? Infinity);
ok(cpu <= 50, "guard scan cpu under 50 ms", `${cpu.toFixed(1)} ms`);

const tmp = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "stash-guard-"));
try {
  const plant = (hook, claudeDeny, opencodeBash) => {
    NodeFS.mkdirSync(NodePath.join(tmp, ".vite-hooks"), { recursive: true });
    NodeFS.mkdirSync(NodePath.join(tmp, ".claude"), { recursive: true });
    NodeFS.writeFileSync(NodePath.join(tmp, ".vite-hooks/pre-commit"), hook);
    NodeFS.writeFileSync(
      NodePath.join(tmp, ".claude/settings.json"),
      JSON.stringify({ permissions: { deny: claudeDeny } }),
    );
    NodeFS.writeFileSync(
      NodePath.join(tmp, "opencode.json"),
      JSON.stringify({ permission: { bash: opencodeBash } }),
    );
  };
  const goodDeny = ["Bash(git stash*)"];
  const goodBash = { "*": "allow", "git stash*": "deny" };

  plant("#!/usr/bin/env sh\nvp staged --no-stash\n", goodDeny, goodBash);
  const good = run([`--root=${tmp}`]);
  ok(good.status === 0, "clean fixture passes", good.stdout.trim());

  plant("#!/usr/bin/env sh\nvp staged\n", goodDeny, goodBash);
  const bare = run([`--root=${tmp}`]);
  ok(
    bare.status === 1 && bare.stderr.includes("--no-stash") && bare.stderr.includes("banned"),
    "bare vp staged hook fails naming --no-stash and the ban",
    bare.stderr.trim().split("\n")[0],
  );

  plant("#!/usr/bin/env sh\nvp staged --no-stash\n", [], goodBash);
  const noClaude = run([`--root=${tmp}`]);
  ok(
    noClaude.status === 1 && noClaude.stderr.includes(".claude/settings.json"),
    "missing Claude deny fails",
    noClaude.stderr.trim().split("\n")[0],
  );

  plant("#!/usr/bin/env sh\nvp staged --no-stash\n", goodDeny, { "*": "allow" });
  const noOpen = run([`--root=${tmp}`]);
  ok(
    noOpen.status === 1 && noOpen.stderr.includes("opencode.json"),
    "missing OpenCode deny fails",
    noOpen.stderr.trim().split("\n")[0],
  );

  const repo = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "stash-repo-"));
  try {
    const env = {
      ...process.env,
      GIT_AUTHOR_NAME: "stash-guard-test",
      GIT_AUTHOR_EMAIL: "test@example.invalid",
      GIT_COMMITTER_NAME: "stash-guard-test",
      GIT_COMMITTER_EMAIL: "test@example.invalid",
    };
    const git = (args) =>
      NodeChildProcess.spawnSync("git", ["-C", repo, ...args], { encoding: "utf8", env });
    ok(git(["init", "-q"]).status === 0, "temp repo init");
    NodeFS.writeFileSync(NodePath.join(repo, "a.txt"), "one\n");
    git(["add", "a.txt"]);
    ok(git(["commit", "-qm", "init"]).status === 0, "temp repo commit");
    const snap0 = run([`--repo=${repo}`, "--snapshot"]);
    ok(
      snap0.status === 0 && snap0.stdout.trim() === "0",
      "snapshot before plant is 0",
      snap0.stdout.trim(),
    );
    NodeFS.writeFileSync(NodePath.join(repo, "a.txt"), "two\n");
    ok(git(["stash", "push", "-m", "planted"]).status === 0, "planted stash in temp repo");
    const snap1 = run([`--repo=${repo}`, "--snapshot"]);
    ok(
      snap1.status === 0 && snap1.stdout.trim() === "1",
      "snapshot after plant is 1",
      snap1.stdout.trim(),
    );
    const grew = run([`--repo=${repo}`, "--assert-unchanged=0"]);
    ok(
      grew.status === 1 &&
        grew.stderr.includes("banned") &&
        grew.stderr.includes("commit to your branch"),
      "grown stash list fails --assert-unchanged naming the ban",
      grew.stderr.trim().split("\n")[0],
    );
    const same = run([`--repo=${repo}`, "--assert-unchanged=1"]);
    ok(same.status === 0, "unchanged stash list passes", same.stdout.trim());
  } finally {
    NodeFS.rmSync(repo, { recursive: true, force: true });
  }
} finally {
  NodeFS.rmSync(tmp, { recursive: true, force: true });
}
process.exit(failed ? 1 : 0);
