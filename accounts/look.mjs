// Puts what the pages share with the phone's page (web/src) and the site in `src/look.gen.ts`, for the Worker to serve.
import { readFileSync, writeFileSync } from "node:fs";
import { buildSync } from "esbuild";

const from = (path) => new URL(path, import.meta.url).pathname;
const scene = buildSync({
  entryPoints: [from("../web/src/scene.ts")],
  bundle: true,
  minify: true,
  format: "iife",
  globalName: "look",
  target: "es2022",
  tsconfigRaw: {},
  write: false,
}).outputFiles[0].text;
// Who a person signs in with: the names and marks the app has them by. A mark in colours has a fill for each of its parts.
const brands = JSON.parse(readFileSync(from("../ui/assets/icons/brands.json"), "utf8"));
const signIns = Object.entries(brands)
  .filter(([, it]) => it.signIn)
  .map(([id, it]) => {
    const parts = it.fills ? it.d.split(/(?<=z) (?=M)/) : [it.d];
    if (it.fills && parts.length !== it.fills.length)
      throw Error(`${id}: ${parts.length} parts, ${it.fills.length} fills`);
    const paths = parts.map(
      (d, i) => `<path${it.fills ? ` fill="${it.fills[i]}"` : ""} d="${d}"/>`,
    );
    return { id, name: it.signIn, box: it.viewBox.join(" "), paths: paths.join("") };
  });
const look = {
  SIGN_INS: signIns,
  SCENE: scene,
  GATE: readFileSync(from("../web/src/gate.css"), "utf8"),
  BRAND: readFileSync(from("../web/src/field/intra.svg"), "utf8").trim(),
};
writeFileSync(
  from("src/look.gen.ts"),
  Object.entries(look)
    .map(([name, text]) => `export const ${name} = ${JSON.stringify(text)};\n`)
    .join(""),
);
