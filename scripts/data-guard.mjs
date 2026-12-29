import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const { spawnSync } = NodeChildProcess;
const { existsSync, lstatSync, readFileSync, readlinkSync, realpathSync, statSync } = NodeFS;
const { basename, dirname, join, resolve, sep } = NodePath;

export function main(argv = process.argv.slice(2)) {
  const args = argv;
  let staged = false;
  let files = [];
  let root = "";
  const ownerOverrides = { home: "", user: "", email: "" };
  let budgetMs = 1500;
  for (let i = 0; i < args.length; i++) {
    const arg = args[i];
    if (arg === "--") continue;
    if (arg === "--staged") staged = true;
    else if (arg === "--files") {
      for (i++; i < args.length && !args[i].startsWith("--"); i++) files.push(args[i]);
      i--;
    } else if (arg.startsWith("--files=")) {
      files.push(arg.slice("--files=".length));
    } else if (arg.startsWith("--root=")) root = arg.slice("--root=".length);
    else if (arg.startsWith("--owner-home="))
      ownerOverrides.home = arg.slice("--owner-home=".length);
    else if (arg.startsWith("--owner-user="))
      ownerOverrides.user = arg.slice("--owner-user=".length);
    else if (arg.startsWith("--owner-email="))
      ownerOverrides.email = arg.slice("--owner-email=".length);
    else if (arg.startsWith("--budget-ms=")) budgetMs = Number(arg.slice("--budget-ms=".length));
    else if (arg.startsWith("--")) {
      console.error(`data-guard: unknown argument ${arg}`);
      return 2;
    } else files.push(arg);
  }
  if (!files.length) staged = true;

  const gitRoot = () => {
    const out = spawnSync("git", ["rev-parse", "--show-toplevel"], { encoding: "utf8" });
    return out.status === 0 ? out.stdout.trim() : "";
  };
  const ROOT = resolve(root || gitRoot() || process.cwd());

  const PROFILE_FILES =
    /^(Bookmarks|Bookmarks\.bak|Encrypted Bookmark|History|History-journal|History-wal|History-shm|Cookies|Cookies-journal|Login Data|Login Data-journal|Web Data|Web Data-journal|Local State|Preferences|Secure Preferences|Top Sites|Top Sites-journal|Current Session|Current Tabs|Last Session|Last Tabs|Favicons|Favicons-journal|Shortcuts|Visited Links|Network Action Predictor|Extension Cookies|Extension State|Extension State-journal|Quota Manager|TransportSecurity|Session Storage|Shared Dictionary|SharedStorage|SharedStorage-wal)$/i;
  const BAD_EXT =
    /\.(sqlite|sqlite3|db|db3|mdb|db-wal|db-shm|db-journal|sqlite-wal|sqlite-shm|sqlite-journal|ldb|sst)$/i;
  const BAD_PATH_SEGMENTS = [
    /(^|\/)Application Support\//,
    /(^|\/)Library\/Caches\//,
    /(^|\/)ops\/pairs\//,
    /(^|\/)\.intra(\/|$)/,
    /(^|\/)\.t3(\/|$)/,
    /(^|\/)(\.?twin|profile-caches?)(\/|$)/i,
    /(^|\/)(Sessions|Local Storage|IndexedDB|Session Storage|Extension State|LevelDB|Sync Data|MANIFEST-\d+)(\/|$)/i,
  ];
  const SQLITE_MAGIC = Buffer.from("SQLite format 3\0", "latin1");
  const LEVELDB_MAGIC = Buffer.from([0x57, 0xfb, 0x80, 0x8b, 0x24, 0x75, 0x47, 0xdb]);
  const SNSS_MAGIC = Buffer.from("SNSS", "latin1");

  function gitConfig(key) {
    const res = spawnSync("git", ["config", "--get", key], { cwd: ROOT, encoding: "utf8" });
    return res.status === 0 ? res.stdout.trim() : "";
  }

  function forbiddenStrings() {
    const out = [];
    const add = (label, value, word = false) => {
      if (value && !out.some((s) => s.value === value)) out.push({ label, value, word });
    };
    let home = ownerOverrides.home;
    let user = ownerOverrides.user;
    let email = ownerOverrides.email;
    if (!home || !user) {
      try {
        const info = NodeOS.userInfo();
        if (!home) home = info.homedir;
        if (!user) user = info.username;
      } catch {}
    }
    if (!home) {
      const envHome = process.env.HOME || "";
      if (/^\/(Users|home)\/[^/]+/.test(envHome)) home = envHome;
    }
    if (!user && home) {
      const base = basename(home);
      if (base && base !== "runner" && base !== "root") user = base;
    }
    if (!email) email = gitConfig("user.email");
    if (home) add("owner home path", home);
    if (user) {
      add("owner username", user, true);
      add("owner home path", `/Users/${user}`);
    }
    if (email && email.includes("@")) add("owner email", email);
    else if (email) add("owner username", email, true);
    for (const key of ["user.email", "user.name"]) {
      const v = gitConfig(key);
      if (!v || v.length <= 3) continue;
      if (key === "user.email" && v.includes("@")) add("owner email", v);
      else add("owner username", v, true);
    }
    return out;
  }

  const forbidden = forbiddenStrings();

  function forbiddenPath(path) {
    const rel = path.replaceAll("\\", "/");
    const base = basename(rel);
    if (PROFILE_FILES.test(base))
      return `browser-profile file name (browser-profile file type) "${base}"`;
    if (BAD_EXT.test(base)) return `SQLite/LevelDB blob extension "${base}"`;
    for (const re of BAD_PATH_SEGMENTS)
      if (re.test(rel))
        return `copied from the twin or a profile cache (profile-cache path "${rel}")`;
    return null;
  }

  function checkFile(displayPath, fsPath, textOnly = null) {
    const problems = [];
    const why = forbiddenPath(displayPath);
    if (why) problems.push(`${displayPath}: ${why}`);
    try {
      if (lstatSync(fsPath).isSymbolicLink()) {
        const raw = readlinkSync(fsPath);
        const target = resolve(dirname(fsPath), raw);
        const real = existsSync(fsPath) ? realpathSync(fsPath) : target;
        if (real !== ROOT && !real.startsWith(ROOT + sep))
          problems.push(`${displayPath}: symlink to a path outside the repository`);
        return problems;
      }
    } catch {
      return problems;
    }
    let buffer = null;
    let content = textOnly;
    if (content === null) {
      try {
        const st = statSync(fsPath);
        if (!st.isFile()) return problems;
        buffer = st.size <= 8_000_000 ? readFileSync(fsPath) : null;
        content = buffer ? buffer.toString("utf8") : "";
      } catch {
        return problems;
      }
    }
    const head = buffer ? buffer.subarray(0, 16) : Buffer.alloc(0);
    const tail = buffer ? buffer.subarray(Math.max(0, buffer.length - 8)) : Buffer.alloc(0);
    if (
      content.includes("SQLite format 3\u0000") ||
      (head.length >= 16 && head.equals(SQLITE_MAGIC))
    ) {
      problems.push(`${displayPath}: SQLite database bytes (a profile store, never a fixture)`);
    }
    if (buffer && (tail.equals(LEVELDB_MAGIC) || head.equals(LEVELDB_MAGIC))) {
      problems.push(`${displayPath}: LevelDB table blob (a profile store, never a fixture)`);
    }
    if (buffer && head.length >= 4 && head.subarray(0, 4).equals(SNSS_MAGIC)) {
      problems.push(
        `${displayPath}: Chromium session binary (SNSS, a profile store, never a fixture)`,
      );
    }
    for (const s of forbidden) {
      if (!s.value) continue;
      if (s.word) {
        const re = new RegExp(
          `(^|[^A-Za-z0-9._-])${s.value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}([^A-Za-z0-9._-]|$)`,
        );
        if (re.test(content)) problems.push(`${displayPath}: contains ${s.label}`);
      } else if (content.includes(s.value)) {
        problems.push(`${displayPath}: contains ${s.label}`);
      }
    }
    return problems;
  }

  function resolveInRoot(path) {
    return NodePath.isAbsolute(path) ? path : join(ROOT, path);
  }

  const problems = [];
  const t0 = process.cpuUsage();
  if (files.length) {
    // A path that is gone, from the disk and from the index, brings nothing in: what a branch deletes passes, as at a commit.
    const missing = files.filter((f) => !lstatSync(resolveInRoot(f), { throwIfNoEntry: false }));
    const listed = missing.length
      ? spawnSync("git", ["ls-files", "-z", "--", ...missing], { cwd: ROOT, encoding: "utf8" })
      : null;
    const kept = listed?.status === 0 ? new Set(listed.stdout.split("\0")) : null;
    const gone = new Set(
      kept ? missing.filter((f) => !kept.has(NodePath.relative(ROOT, resolveInRoot(f)))) : [],
    );
    for (const f of files) {
      if (gone.has(f)) continue;
      problems.push(...checkFile(f, resolveInRoot(f)));
    }
  } else if (staged) {
    const names = spawnSync("git", ["diff", "--cached", "--name-only", "--diff-filter=ACMR"], {
      cwd: ROOT,
      encoding: "utf8",
    })
      .stdout.split("\n")
      .map((s) => s.trim())
      .filter(Boolean);
    for (const name of names) {
      const abs = join(ROOT, name);
      const status = spawnSync("git", ["diff", "--cached", "--name-status", "--", name], {
        cwd: ROOT,
        encoding: "utf8",
      }).stdout.trim();
      const added = status.startsWith("A");
      if (added) {
        problems.push(...checkFile(name, abs));
        continue;
      }
      const why = forbiddenPath(name);
      if (why) problems.push(`${name}: ${why}`);
      const patch = spawnSync("git", ["diff", "--cached", "--unified=0", "--", name], {
        cwd: ROOT,
        encoding: "utf8",
      }).stdout;
      const addedLines = patch
        .split("\n")
        .filter((l) => l.startsWith("+") && !l.startsWith("+++"))
        .map((l) => l.slice(1))
        .join("\n");
      if (addedLines) {
        problems.push(
          ...checkFile(name, abs, addedLines).filter(
            (p) =>
              !p.includes("SQLite database bytes") || addedLines.includes("SQLite format 3\u0000"),
          ),
        );
      }
    }
  }
  const used = process.cpuUsage(t0);
  const cpuMs = (used.user + used.system) / 1000;

  if (problems.length) {
    for (const p of new Set(problems)) console.error(`data-guard: refused — ${p}`);
    console.error(
      "data-guard: commit refused: real browser-profile or owner data never enters the repo — write a synthetic generator from measured counts/shapes instead.",
    );
    return 1;
  }
  if (cpuMs > budgetMs) {
    console.error(`data-guard: FAIL scan cpu ${cpuMs.toFixed(1)} ms exceeds budget ${budgetMs} ms`);
    return 1;
  }
  const count = files.length ? `${files.length} file(s)` : "staged";
  console.log(
    `data-guard: ok (${count}, no profile data or owner identity, cpu ${cpuMs.toFixed(1)} ms)`,
  );
}
const isMain =
  process.argv[1] &&
  NodePath.resolve(process.argv[1]) === NodePath.resolve(NodeURL.fileURLToPath(import.meta.url));
if (isMain) process.exit(main());
