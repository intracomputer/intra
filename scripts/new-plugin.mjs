import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const { existsSync, mkdirSync, readdirSync, readFileSync, writeFileSync } = NodeFS;
const { dirname, join, relative } = NodePath;

const repo = join(dirname(NodeURL.fileURLToPath(import.meta.url)), "..");
const template = join(repo, "scripts/plugin-template");
const args = process.argv.slice(2);
const into = args.includes("--into")
  ? args.splice(args.indexOf("--into"), 2)[1]
  : join(repo, "plugins");
const [id] = args;

if (!id || args.length !== 1) {
  console.error("usage: ./dev new <id> [--into <plugins folder>]   (id: lowercase, such as notes)");
  process.exit(2);
}
if (!/^[a-z][a-z0-9]*$/.test(id) || id === "hub" || id === "plugins") {
  console.error(
    `new: "${id}" is not a plug-in id: route names are "<area>.<verb>" in lowercase, so an id has no dash — lowercase letters and digits, starting with a letter`,
  );
  process.exit(2);
}
const reserved = readdirSync(join(repo, "contract/routes"), { withFileTypes: true })
  .filter((entry) => entry.isDirectory())
  .map((entry) => entry.name);
if (reserved.includes(id)) {
  console.error(
    `new: "${id}" is one of the hub's own route sets (${reserved.join(", ")}); pick another id`,
  );
  process.exit(2);
}
const out = join(into, id);
if (existsSync(out)) {
  console.error(`new: ${out} exists; pick another id or remove it`);
  process.exit(1);
}

const name = id
  .split("-")
  .map((word) => word[0].toUpperCase() + word.slice(1))
  .join(" ");
const fill = (text) => text.replaceAll("__ID__", id).replaceAll("__NAME__", name);

const written = [];
const copy = (from, to) => {
  for (const entry of readdirSync(from, { withFileTypes: true })) {
    const source = join(from, entry.name);
    const target = join(to, fill(entry.name).replace(/\.tmpl$/, ""));
    if (entry.isDirectory()) {
      copy(source, target);
      continue;
    }
    mkdirSync(to, { recursive: true });
    writeFileSync(target, fill(readFileSync(source, "utf8")));
    written.push(relative(repo, target));
  }
};
copy(template, out);

console.log(written.sort().join("\n"));
console.log(`\nnew: ${name} is at ${relative(repo, out) || out}. Next:
  ./dev test ${id} -k <words>   its program's tests named so
  ./dev check                  what the diff touches
  plugins/README.md            what each file is for, and how to grow it`);
