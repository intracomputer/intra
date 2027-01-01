import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import * as NodeURL from "node:url";

const HERE = NodePath.dirname(NodeURL.fileURLToPath(import.meta.url));
const GUARD = NodePath.join(HERE, "kit-guard.mjs");
let failed = 0;
const ok = (cond, label, extra = "") => {
  console.log(`${cond ? "ok" : "FAIL"} - ${label}${extra ? ` (${extra})` : ""}`);
  if (!cond) failed++;
};
const run = (args) => NodeChildProcess.spawnSync("node", [GUARD, ...args], { encoding: "utf8" });

const real = run([]);
ok(real.status === 0, "the screens pass", real.stderr.trim());

const tmp = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "kit-guard-"));
try {
  for (const at of [
    "ui/screens/code",
    "ui/screens/welcome",
    "ui/shell",
    "ui/viewer",
    "ui/host",
    "plugins/a",
    "hub",
  ])
    NodeFS.mkdirSync(NodePath.join(tmp, at), { recursive: true });
  NodeFS.writeFileSync(NodePath.join(tmp, "ui/viewer/plain.blood"), "namespace viewer\n");
  const plant = (source, at = "ui/screens/code/a.blood") => {
    const file = NodePath.join(tmp, at);
    NodeFS.writeFileSync(file, source);
    const { status } = run([tmp]);
    NodeFS.rmSync(file);
    return status;
  };
  // Each line is one that a screen had.
  const refused = {
    "a hover fill":
      "v.style(ui.Style { hover_bg: .Some(t.color(.ItemHighlightBg)), radius: t.radius(.Md) })",
    "what shows on hover":
      "ui.Style { opacity: 0.0, hover_opacity: .Some(1.0), inherit_hover: true }",
    "a movement": "let _ = v.moves(ui.Moves { from: .Some(away) })",
    "a colour": "let ink = ui.Color { r: 1.0, g: 0.0, b: 0.0, a: 1.0 }",
    "the size of an icon":
      'kit.icon(mut v, cx, "$key-caret", .Caret, .{ size: 12.0, ink: .MutedForeground })',
    "a round button in a row":
      'kit.icon_button(mut v, cx, "x", .X, "Dismiss", .{ ink: .Some(.MutedForeground), size: .Xs, round: true }, .Shut)',
    "a thread's marks":
      'kit.provider_mark(mut v, cx, "x-logo", models.mark_of(w.providers(), x.provider), small)',
    "a first letter cut by bytes": 'let first = "${words[0..1].upper()}${words[1..]}"',
    "two ways that are one":
      ".{ type: .Small, ink: if on { .MutedForeground } else { .MutedForeground } }",
  };
  for (const [what, line] of Object.entries(refused)) {
    ok(plant(line) === 1, `${what} typed by hand is refused`);
    ok(plant(line, "ui/shell/a.blood") === 1, `${what} is refused in the shell too`);
  }
  const fine = [
    "v.style(t.live(.Row, false, ui.Style { radius: t.radius(.Md) }))",
    "fn found_ink(t: kit.Theme, now: bool) -> ui.Color {",
    'kit.icon(mut v, cx, "x", .Caret, .{ size: cx.theme.sizes.s_icon_xs })',
    'kit.button(mut v, cx, "x", "Fix a bug", .{ size: .Xs, round: true }, .Pick)',
    "ink: if on { .Foreground } else { .MutedForeground }",
    "/// Its hover_bg: is the kit's.",
  ];
  for (const line of fine) ok(plant(line) === 0, `passes: ${line}`);
  for (const at of ["plugins/a/a.blood", "hub/a.blood"]) {
    ok(
      plant("        step.push(command[i..i + 1])", at) === 1,
      `one byte of any text is refused in ${at}`,
    );
    ok(
      plant("    if text.byte(i) < '0' { break }\n    digits.push(text[i..i + 1])", at) === 0,
      `a byte that was looked at passes in ${at}`,
    );
  }
  ok(
    plant("ui.Moves { }", "ui/screens/welcome/a.blood") === 0,
    "the welcome's scene has its own times",
  );
  ok(
    plant(
      "        ui.dispatch(mut l.scene, mut l.stage, .Back { id: r.id, answer: move answer })",
      "ui/host/a.blood",
    ) === 1,
    "an answer told at the last frame's time is refused",
  );
  ok(
    plant("    ui.dispatch(mut l.scene, mut l.stage, ev)", "ui/host/a.blood") === 0,
    "the one door for what comes from outside passes",
  );
} finally {
  NodeFS.rmSync(tmp, { recursive: true, force: true });
}
process.exit(failed ? 1 : 0);
