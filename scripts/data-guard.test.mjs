import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
const GUARD = NodePath.join(HERE, "data-guard.mjs");
const tmp = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "data-guard-"));
let failed = 0;
const ok = (cond, label, extra = "") => {
  console.log(`${cond ? "ok" : "FAIL"} - ${label}${extra ? ` (${extra})` : ""}`);
  if (!cond) failed++;
};
const OWNER = [
  "--owner-home=/Users/planted",
  "--owner-user=planted",
  "--owner-email=planted@example.test",
];
const run = (args) =>
  NodeChildProcess.spawnSync("node", [GUARD, `--root=${tmp}`, ...OWNER, ...args], {
    encoding: "utf8",
  });
const put = (rel, data) => {
  const full = NodePath.join(tmp, rel);
  NodeFS.mkdirSync(NodePath.dirname(full), { recursive: true });
  NodeFS.writeFileSync(full, data);
  return rel;
};

try {
  const clean = put(
    "fixtures/synthetic-generated.json",
    '{"rows": 42, "title": "synthetic fixture"}\n',
  );
  const rClean = run([clean]);
  ok(rClean.status === 0, "clean synthetic fixture passes", rClean.stdout.trim());

  const sqlite = Buffer.concat([Buffer.from("SQLite format 3\0", "latin1"), Buffer.alloc(64, 7)]);
  const cases = [
    [put("fixtures/copy/History", "a b c\n"), "browser-profile file type"],
    [put("fixtures/sample.sqlite3", sqlite), "SQLite"],
    [
      put(
        "fixtures/table.ldb",
        Buffer.concat([
          Buffer.alloc(16),
          Buffer.from([0x57, 0xfb, 0x80, 0x8b, 0x24, 0x75, 0x47, 0xdb]),
        ]),
      ),
      "LevelDB",
    ],
    [put("fixtures/page.json", '{"url":"file:///Users/planted/.intra/x"}\n'), "owner home path"],
    [put("fixtures/user.json", '{"by":"planted"}\n'), "owner username"],
    [put("fixtures/mail.json", '{"mail":"planted@example.test"}\n'), "owner email"],
    [put(".twin/root/history.json", "{}\n"), "twin"],
    [put("fixtures/Library/Application Support/Intra/Default/Bookmarks", "{}\n"), "profile"],
    [
      put(
        "fixtures/innocent.session",
        Buffer.concat([Buffer.from("SNSS", "latin1"), Buffer.alloc(24)]),
      ),
      "SNSS",
    ],
    [put("fixtures/innocent.sqlite-wal", "wal\n"), "SQLite/LevelDB blob extension"],
    [put("fixtures/Sessions/Session_1", "session bytes\n"), "profile-cache path"],
    [put("fixtures/Shared Dictionary", "dict\n"), "browser-profile file type"],
  ];
  for (const [rel, needle] of cases) {
    const r = run([rel]);
    ok(
      r.status === 1 && r.stderr.includes(needle),
      `planted ${needle} fails naming it`,
      r.stderr.trim().split("\n")[0],
    );
  }
  const magic = put("fixtures/innocent.dat", sqlite);
  const rMagic = run([magic]);
  ok(rMagic.status === 1 && rMagic.stderr.includes("SQLite"), "SQLite magic under any name fails");
  const log = put("fixtures/plain.log", "a plain text fixture log\n");
  ok(run([log]).status === 0, "plain text log passes");
  const link = NodePath.join(tmp, "fixtures/planted-link.txt");
  NodeFS.symlinkSync("/etc/hosts", link);
  const rLink = run(["fixtures/planted-link.txt"]);
  ok(
    rLink.status === 1 && rLink.stderr.includes("symlink to a path outside the repository"),
    "symlink out of the repository fails",
    rLink.stderr.trim().split("\n")[0],
  );
  const lost = "fixtures/lost.db";
  ok(run([lost]).status === 1, "outside a repository a path that is not there fails");
  const git = (...args) => NodeChildProcess.spawnSync("git", args, { cwd: tmp });
  git("init", "-q");
  ok(run([lost]).status === 0, "a file the branch deletes passes");
  const rMixed = run([lost, "fixtures/sample.sqlite3"]);
  ok(
    rMixed.status === 1 && !rMixed.stderr.includes(lost) && rMixed.stderr.includes("sample"),
    "beside one that is there, that one still fails",
  );
  put(lost, sqlite);
  git("add", lost);
  NodeFS.rmSync(NodePath.join(tmp, lost));
  ok(run([lost]).status === 1, "gone from the disk but still in the index fails");
} finally {
  NodeFS.rmSync(tmp, { recursive: true, force: true });
}
process.exit(failed ? 1 : 0);
