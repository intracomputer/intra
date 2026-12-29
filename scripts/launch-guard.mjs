import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
const DEFAULT_ROOT = NodePath.join(HERE, "..");
const ROOTS = ["scripts", "ui/host", "dev"];
const CODE = /(?:^dev|\.(?:sh|zsh|bash|py|mjs|cjs|js|ts))$/;
const SELF = /^scripts\/launch-guard(\.test)?\.mjs$/;
const FLAGS = ["--use-mock-keychain", "--password-store=basic"];
const LAUNCH = /--user-data-dir=|\bopen\s[^\n|;&]*(?:\\\n[^\n|;&]*)*--args\b/g;

function walk(dir, root, out) {
  let entries;
  try {
    entries = NodeFS.readdirSync(dir, { withFileTypes: true });
  } catch {
    return;
  }
  for (const entry of entries) {
    if (entry.name === "node_modules" || entry.name === "target") continue;
    const full = NodePath.join(dir, entry.name);
    if (entry.isDirectory()) walk(full, root, out);
    else if (entry.isFile()) out.push(NodePath.relative(root, full));
  }
}

function shellCommand(text, at) {
  let start = text.lastIndexOf("\n", at - 1) + 1;
  while (start > 1 && text[start - 2] === "\\") start = text.lastIndexOf("\n", start - 2) + 1;
  let end = text.indexOf("\n", at);
  while (end > 0 && text[end - 1] === "\\") end = text.indexOf("\n", end + 1);
  return text.slice(start, end < 0 ? text.length : end);
}

function argumentList(text, at) {
  let depth = 0;
  for (let i = at; i >= 0; i--) {
    if (text[i] === "]") depth++;
    else if (text[i] === "[" && depth-- === 0) {
      let open = 0;
      for (let j = i; j < text.length; j++) {
        if (text[j] === "[") open++;
        else if (text[j] === "]" && --open === 0) return text.slice(i, j + 1);
      }
      break;
    }
  }
  return shellCommand(text, at);
}

export function checkLaunches({ root = DEFAULT_ROOT } = {}) {
  const rels = [];
  for (const rel of ROOTS) {
    const full = NodePath.join(root, rel);
    if (NodeFS.existsSync(full) && NodeFS.statSync(full).isFile()) rels.push(rel);
    else walk(full, root, rels);
  }
  const violations = [];
  let launches = 0;
  for (const rel of rels.sort()) {
    if (!CODE.test(rel) || SELF.test(rel)) continue;
    const text = NodeFS.readFileSync(NodePath.join(root, rel), "utf8");
    for (const m of text.matchAll(LAUNCH)) {
      const lineStart = text.lastIndexOf("\n", m.index) + 1;
      if (/^\s*(?:#|\/\/)/.test(text.slice(lineStart, m.index))) continue;
      if (/^--user-data-dir=[^"'`\n]*["'`]\s+in\s/.test(text.slice(m.index, m.index + 200)))
        continue;
      launches++;
      const shell = /(?:^dev|\.(?:sh|zsh|bash))$/.test(rel);
      const command = shell ? shellCommand(text, m.index) : argumentList(text, m.index);
      if (command.includes("INTRA_QUIET_CHROMIUM_FLAGS")) continue;
      const missing = FLAGS.filter((flag) => !command.includes(flag));
      if (missing.length)
        violations.push({ file: rel, line: text.slice(0, m.index).split("\n").length, missing });
    }
  }
  return { ok: violations.length === 0, violations, launches };
}

export function main(argv = process.argv.slice(2)) {
  let root = DEFAULT_ROOT;
  for (const arg of argv) {
    if (arg.startsWith("--root=")) root = arg.slice(7);
    else {
      console.error(`launch-guard: unknown flag ${arg}`);
      return 2;
    }
  }
  const r = checkLaunches({ root });
  if (r.ok) {
    console.log(`launch-guard: ok (${r.launches} browser launches, all on the mock keychain)`);
    return 0;
  }
  for (const v of r.violations)
    console.error(
      `launch-guard: ${v.file}:${v.line}: this browser launch can reach the owner's keychain — add ${v.missing.join(" ")} to the same command`,
    );
  return 1;
}

const isMain =
  process.argv[1] &&
  NodePath.resolve(process.argv[1]) === NodePath.resolve(NodeURL.fileURLToPath(import.meta.url));
if (isMain) process.exit(main());
