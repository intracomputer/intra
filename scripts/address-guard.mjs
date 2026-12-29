import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
const SCREEN = "ui/screens/browser";
const STORIES = "plugins/browser/house/stories";
const SEND = /\bBrowser(?:Open|NativeNavigate)Input\s*\{([^}]*)\}/g;
const RAW = /["'`](browser\.open|browser-native\.navigate)["'`]\s*,\s*["'`{$]/;
const ADDRESS = /^([a-z][a-z0-9+.-]*:\S)/i;
const walk = (dir) =>
  NodeFS.readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? walk(NodePath.join(dir, e.name)) : [NodePath.join(dir, e.name)],
  );

const expectations = (node) => {
  if (!node || typeof node !== "object") return [];
  const sends =
    node.sent === "browser.open" ||
    (node.sent === "browser-native.navigate" && node.input?.kind === "url");
  const own = sends && typeof node.input?.url === "string" ? [node.input.url] : [];
  return own.concat(Object.values(node).flatMap(expectations));
};

export function main(argv = process.argv.slice(2)) {
  const root = argv[0] ?? NodePath.join(HERE, "..");
  const found = [];
  for (const file of walk(NodePath.join(root, SCREEN))) {
    const name = NodePath.relative(root, file);
    if (!name.endsWith(".blood") || name.endsWith("_tests.blood")) continue;
    const text = NodeFS.readFileSync(file, "utf8");
    const at = (index) => `${name}:${text.slice(0, index).split("\n").length}`;
    for (const m of text.matchAll(SEND)) {
      if (/\burl\b/.test(m[1]) && !/\burl:\s*(?:\.Some\()?sendable\(/.test(m[1]))
        found.push(`${at(m.index)}: send the address through sendable (${SCREEN}/address.blood)`);
    }
    text.split("\n").forEach((line, i) => {
      if (/\broute\(/.test(line) && RAW.test(line))
        found.push(`${name}:${i + 1}: call hub.browser_open or hub.browser_native_navigate`);
    });
  }
  for (const file of walk(NodePath.join(root, STORIES))) {
    const name = NodePath.relative(root, file);
    if (!name.endsWith(".json")) continue;
    for (const url of expectations(JSON.parse(NodeFS.readFileSync(file, "utf8"))))
      if (!ADDRESS.test(url))
        found.push(`${name}: expects ${JSON.stringify(url)} to be sent, which is not an address`);
  }
  if (found.length) {
    console.error(`address-guard: refused\n  ${found.join("\n  ")}`);
    return 1;
  }
  console.log("address-guard: ok");
  return 0;
}

const isMain =
  process.argv[1] &&
  NodePath.resolve(process.argv[1]) === NodePath.resolve(NodeURL.fileURLToPath(import.meta.url));
if (isMain) process.exit(main());
