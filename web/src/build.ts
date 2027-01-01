// Puts the page in `dist`: the screen (scripts/web-screen.sh), this folder's own files, each file under a name that says
// what is in it, and the headers. `SCREEN` names a screen already built; `INTRA_ACCOUNTS` and `INTRA_RELAY` other services.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import {
  cpSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { stripTypeScriptTypes } from "node:module";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { buildSync } from "esbuild";

const web = fileURLToPath(new URL("..", import.meta.url));
const dist = process.env.DIST ?? join(web, "dist");
const accounts = new URL(process.env.INTRA_ACCOUNTS ?? "https://accounts.intra.computer").origin;
const relay = (process.env.INTRA_RELAY ?? "wss://relay.intra.computer").replace(/\/$/, "");

const made = mkdtempSync(join(tmpdir(), "web-"));
let screen = process.env.SCREEN;
if (!screen) {
  screen = join(made, "screen");
  execFileSync(join(web, "../scripts/web-screen.sh"), [screen], { stdio: "inherit" });
}

// Nothing goes to a phone that was not used as a phone first: typed in with every kind of keyboard, scrolled, held, gone back from.
if (process.argv.includes("--prove"))
  execFileSync("node", [join(web, "../ui/webchat/prove-phone.mjs"), screen, join(made, "seen")], {
    stdio: "inherit",
  });

const files = new Map<string, Buffer>();
// The `.br` is for a server that compresses nothing by itself.
for (const name of readdirSync(screen))
  if (name !== "fonts" && name !== "index.html" && !name.endsWith(".br"))
    files.set(name, readFileSync(join(screen, name)));
files.set(
  "main.js",
  Buffer.from(stripTypeScriptTypes(readFileSync(join(web, "src/main.ts"), "utf8"))),
);
for (const name of ["page.css", "gate.css"]) files.set(name, readFileSync(join(web, "src", name)));
const scene = buildSync({
  entryPoints: [join(web, "src/scene.ts")],
  bundle: true,
  minify: true,
  format: "esm",
  target: "es2022",
  tsconfigRaw: {},
  write: false,
});
files.set("scene.js", Buffer.from(scene.outputFiles[0]!.contents));
files.set("config.json", Buffer.from(JSON.stringify({ accounts, relay })));

const hashOf = (...parts: Buffer[]) => {
  const hash = createHash("sha256");
  for (const part of parts) hash.update(part);
  return hash.digest("hex").slice(0, 16);
};
const fontFiles = readdirSync(join(screen, "fonts"), { recursive: true, withFileTypes: true })
  .filter((it) => it.isFile())
  .map((it) => join(it.parentPath, it.name))
  .sort();
const fonts = `fonts.${hashOf(...fontFiles.map((file) => readFileSync(file)))}`;

rmSync(dist, { recursive: true, force: true });
mkdirSync(dist, { recursive: true });
cpSync(join(screen, "fonts"), join(dist, fonts), { recursive: true });

/** The name a file is served by. What it names of the others is renamed in it first, so that its own name says so too. */
const named = new Map<string, string>();
const rename = (text: string): string => {
  for (const name of files.keys()) {
    const found = new RegExp(`(["'](?:\\./)?)${name.replaceAll(".", "\\.")}(?=["'\`])`, "g");
    if (found.test(text)) {
      const to = put(name);
      text = text.replace(found, (_, before: string) => before + to);
    }
  }
  return text.replaceAll("url(fonts/", `url(${fonts}/`);
};
function put(name: string): string {
  const done = named.get(name);
  if (done) return done;
  const raw = files.get(name)!;
  const bytes = /\.(js|css|json|webmanifest)$/.test(name)
    ? Buffer.from(rename(raw.toString()))
    : raw;
  const to = name.replace(/(\.[^.]+)$/, `.${hashOf(bytes)}$1`);
  named.set(name, to);
  writeFileSync(join(dist, to), bytes);
  return to;
}
for (const name of files.keys()) put(name);

// The accounts service's pages wear the same letters, and find them here under a name that stays.
cpSync(join(screen, "fonts/HostGrotesk.ttf"), join(dist, "HostGrotesk.ttf"));

const brand = readFileSync(join(web, "src/field/intra.svg"), "utf8").trim();
const page = readFileSync(join(screen, "index.html"), "utf8")
  .replace(
    '<meta charset="utf-8">',
    '<meta charset="utf-8">\n<meta name="referrer" content="no-referrer">',
  )
  .replace(
    '<link rel="stylesheet" href="screen.css">',
    '<link rel="stylesheet" href="screen.css">\n<link rel="stylesheet" href="gate.css">\n<link rel="stylesheet" href="page.css">',
  )
  .replace(
    '<script type="module" src="main.js"></script>',
    `<div id="gate" class="gate" hidden>
  <div class="brand">${brand}</div>
  <div class="says">
    <h1 id="title"></h1>
    <p id="words"></p>
    <ol id="steps" hidden></ol>
  </div>
  <div class="does">
    <div id="picks" hidden></div>
    <button id="go" type="button" hidden></button>
    <a id="get" class="button" href="https://intra.computer" hidden>Get Intra for Mac</a>
    <button id="leave" class="quiet" type="button" hidden></button>
  </div>
</div>
<div id="banner" hidden><span id="said" role="status"></span><button id="again" type="button" hidden>Try again</button></div>
<script type="module" src="main.js"></script>`,
  );
writeFileSync(join(dist, "index.html"), rename(page));

// The one style a script writes: the screen's own fallback for what a screen reader is given (ui/blood-ui/web/js/host.js).
const style = /const HOST_STYLE_CSS = `([^`]*)`/.exec(
  readFileSync(join(screen, "host.js"), "utf8"),
)![1]!;
const policy = [
  "default-src 'none'",
  // The screen is wasm; no script is on the page or made from words.
  "script-src 'self' 'wasm-unsafe-eval'",
  `style-src 'self' 'sha256-${createHash("sha256").update(style).digest("base64")}'`,
  "font-src 'self'",
  "img-src 'self' data: blob:",
  // A film comes through the page's own worker (film.js).
  "media-src 'self'",
  "worker-src 'self'",
  "manifest-src 'self'",
  // A page that is not ours stands in a frame of this origin (webs.js), and can't be sent anywhere else.
  "frame-src 'self'",
  `connect-src 'self' ${accounts} ${relay}`,
  "base-uri 'none'",
  "form-action 'none'",
  "frame-ancestors 'none'",
].join("; ");
// A file named by what is in it never changes. Only those say so: what `/*` said of caching would be added to `/`'s own.
const kept = [...named.values()].map((name) => `/${name}`).concat(`/${fonts}/*`);
// The frame a lead's Home and a diagram stand in: what an agent wrote runs there, with no origin, no network and nothing of ours.
const frame = `/${named.get("frame.html")}`;
const framed = [
  "default-src 'none'",
  "script-src 'unsafe-inline'",
  "style-src 'unsafe-inline'",
  "img-src data:",
  "font-src data:",
  "base-uri 'none'",
  "form-action 'none'",
  "frame-ancestors 'self'",
  "sandbox allow-scripts",
].join("; ");
// `no-transform`: else Cloudflare puts a script of its own on the page, for its counts.
writeFileSync(
  join(dist, "_headers"),
  `/*
  Content-Security-Policy: ${policy}
  Referrer-Policy: no-referrer
  Cross-Origin-Opener-Policy: same-origin
  X-Content-Type-Options: nosniff
  Strict-Transport-Security: max-age=63072000; includeSubDomains
/
  Cache-Control: no-store, no-transform
/HostGrotesk.ttf
  Access-Control-Allow-Origin: ${accounts}
  Cache-Control: public, max-age=86400
${kept.map((path) => `${path}\n  Cache-Control: public, max-age=31536000, immutable\n${path === frame ? `  ! Content-Security-Policy\n  Content-Security-Policy: ${framed}\n` : ""}`).join("")}`,
);
rmSync(made, { recursive: true, force: true });
console.log(`web: ${dist}`);
