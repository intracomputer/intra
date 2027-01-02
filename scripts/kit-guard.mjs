/** What the kit says once is not said again by hand in a screen: how a thing answers the pointer, how it moves, its colours
 *  and the sizes of its icons (ui/kit/README.md). `kit-guard.mjs [root]`. */
import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
const SCREENS = ["ui/screens", "ui/shell", "ui/viewer"];
/** The window itself, which has a rule of its own and none of the screens'. */
const HOST = "ui/host";
/** A muted line of its own, `wrap` or `w: .Fill`, that puts a value into a sentence: "Works in ${folder}". */
const sentenceOf = (line) => {
  const words =
    /\bkit\.text\(mut v, cx, (?:"[^"]*"|\w+), "([^"]*\$[^"]*)".*\bMutedForeground\b/.exec(
      line,
    )?.[1];
  if (!words || !/\bwrap: true\b|\bw: \.Fill\b/.test(line)) return false;
  return (words.replace(/\$\{[^}]*\}|\$\w+/g, "").match(/\b[A-Za-z]{2,}\b/g) ?? []).length >= 2;
};
const RULES = [
  {
    is: /\b(?:hover|pressed)_(?:bg|border|opacity|color)\s*:/,
    says: "a hover typed by hand: Theme.live, Theme.line, kit.SHY or kit.GIVES_WAY (ui/kit/states.blood)",
  },
  {
    is: /\bui\.motion\.|\bkit\.over\(|\bui\.Moves\b/,
    says: "a movement of its own: ui/kit/motion.blood has how long and along which curve",
  },
  {
    is: /(?<!-> )\bui\.Color\s*\{|\bfrom_rgb\(0x|\bColor\.rgb/,
    says: "a colour typed by hand: Theme.color of a Tone",
  },
  {
    is: /\bicon\(.*\bsize: 1[246]\.0\b/,
    says: "the size of an icon typed by hand: sizes.s_icon (16, what it is without one), s_icon_sm or s_icon_xs",
  },
  {
    is: /\bicon_button\(.*(?:\.Xs\b.*\bround: true|\bround: true\b.*\.Xs\b)/,
    says: "a round button in a row: a small one has arene's corner, as `kit.act` has",
  },
  {
    is: /\bif [^{}]+ \{ (\.\w+) \} else \{ \1 \}/,
    says: "both ways say the same: drop the `if`",
  },
  {
    is: /\b(?:mark_of\(\w+\.providers\(\), \w+\.provider\)|thread_tile\(|kit\.(?:pill|item|item_with|menu_item|card_row|text)\(.*\bChatDots\b.*\.title\b)/,
    says: "a thread drawn by hand: hand models.thread_face(w, id) to kit.thread_chip, thread_item or thread_marks (ui/kit/thread_face.blood)",
    // What makes the row in the sidebar and the face, and what is about an agent or a project alone.
    but: [
      "ui/screens/code/models/face.blood",
      "ui/screens/code/house/side.blood",
      "ui/screens/code/house/head.blood",
      "ui/screens/code/projects.blood",
      "ui/screens/code/chat/line.blood",
      "ui/screens/tasks/list.blood",
    ],
  },
  {
    is: /\bkit\.text\(.*"(?:No|Nothing|None) .*\bMutedForeground\b/,
    says: "a line that says there is nothing: draw no line (a whole empty page: kit.empty; what floats: kit.empty_in_popup)",
  },
  {
    is: { test: (line) => sentenceOf(line) },
    says: "a fact written as a sentence: its mark and its value, by kit.fact (ui/kit/chips.blood)",
  },
  {
    at: HOST,
    is: /\bui\.dispatch\(mut l\.scene(?!, mut l\.stage, ev\)$)/,
    says: "told at the time of the last frame, so what it times ends too soon: Live.tell (ui/host/live.blood)",
  },
];
/** Text cut one byte at a time stops the whole program on an é: every chat with it, or the window. */
const ONE_BYTE = {
  first: /\[0?\.\.1\]/,
  next: /\[([\w.]+)\.\.\1 \+ 1\]/,
  // Its byte was looked at just before, or it is one of the digits.
  known: /byte\(|_bytes\(|\bHEX\b|\bDIGITS\b|\bdigits\b/,
  says: "text cut by one byte, which stops the program on an é: cut at the marks you look for, or look at its byte first (a first letter: kit.first_up, kit.first_down)",
};
const PROGRAMS = ["ui", "plugins", "hub"];
// The welcome's scene moves as a whole, by its own times.
const APART = ["ui/screens/welcome/"];

const walk = (dir) =>
  NodeFS.readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? walk(NodePath.join(dir, e.name)) : [NodePath.join(dir, e.name)],
  );

export function main(argv = process.argv.slice(2)) {
  const root = argv[0] ?? NodePath.join(HERE, "..");
  const found = [];
  let files = 0;
  for (const file of [...SCREENS, HOST].flatMap((s) => walk(NodePath.join(root, s)))) {
    const name = NodePath.relative(root, file);
    if (!name.endsWith(".blood") || name.endsWith("_tests.blood")) continue;
    if (APART.some((a) => name.startsWith(a))) continue;
    files++;
    const rules = RULES.filter((r) => (r.at === HOST) === name.startsWith(`${HOST}/`));
    NodeFS.readFileSync(file, "utf8")
      .split("\n")
      .forEach((line, i) => {
        if (/^\s*\/\//.test(line)) return;
        for (const r of rules)
          if (r.is.test(line) && !r.but?.includes(name)) found.push(`${name}:${i + 1}: ${r.says}`);
      });
  }
  for (const file of PROGRAMS.flatMap((s) => walk(NodePath.join(root, s)))) {
    const name = NodePath.relative(root, file);
    if (!name.endsWith(".blood") || name.endsWith("_tests.blood")) continue;
    const lines = NodeFS.readFileSync(file, "utf8").split("\n");
    lines.forEach((line, i) => {
      if (/^\s*\/\//.test(line)) return;
      const known = ONE_BYTE.known.test(lines.slice(Math.max(0, i - 3), i + 1).join("\n"));
      if (ONE_BYTE.first.test(line) || (ONE_BYTE.next.test(line) && !known))
        found.push(`${name}:${i + 1}: ${ONE_BYTE.says}`);
    });
  }
  if (!files) found.push(`no screens under ${root}`);
  if (found.length) {
    console.error(`kit-guard: refused\n  ${found.join("\n  ")}`);
    return 1;
  }
  console.log(`kit-guard: ok (${files} files)`);
  return 0;
}

const isMain =
  process.argv[1] &&
  NodePath.resolve(process.argv[1]) === NodePath.resolve(NodeURL.fileURLToPath(import.meta.url));
if (isMain) process.exit(main());
