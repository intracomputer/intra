// page-shade.mjs <repo> <out shades.js>: every shader of the app (`shader_of` in ui/kit/bloom.blood, Metal in strings of Blood) as the GLSL a
// page draws with (ui/blood-ui/web/js/shade.js). Both are C with vectors, so the few words that differ are put in the other's. One this can't
// read stops the build, and one the page's own compiler refuses fails `ui/webchat/prove-phone.mjs`: none is ever left out in silence.
import { readFileSync, readdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";

// Drawn only by what the page doesn't have, and why.
const NOT_ON_A_PAGE = {
  HELLO_SLOT: "the first minutes on a Mac",
  FIELD_SLOT: "the first minutes on a Mac",
  PLANT_SLOT: "the first minutes on a Mac",
};
// A list longer than this is given as a picture: a phone would copy it for every point it paints.
const LONG = 64;

const [repo, to] = process.argv.slice(2);
const kit = join(repo, "ui/kit");
const blood = readdirSync(kit)
  .filter((name) => name.endsWith(".blood"))
  .map((name) => readFileSync(join(kit, name), "utf8"))
  .join("\n");
const metals = new Map(
  [...blood.matchAll(/^const (\w+_METAL): str = """\n([^]*?)"""/gm)].map((m) => [m[1], m[2]]),
);
const slots = new Map(
  [...blood.matchAll(/^const (\w+_SLOT): u32 = (\d+)$/gm)].map((m) => [m[1], Number(m[2])]),
);
const arms = new Map(
  [
    .../^fn shader_of\(slot: u32\) -> str \{\n([^]*?)^\}/m
      .exec(blood)[1]
      .matchAll(/^ +(\w+_SLOT) => (.+)$/gm),
  ].map((m) => [m[1], m[2]]),
);

const metalOf = (slot) => {
  const parts = arms.get(slot)?.match(/\w+_METAL/g);
  if (!parts) throw Error(`${slot}: shader_of has no source for it that page-shade.mjs can read`);
  return parts
    .map((name) => {
      if (!metals.has(name)) throw Error(`${slot}: ui/kit has no ${name}`);
      return metals.get(name);
    })
    .join("");
};

const glslOf = (metal) => {
  const structs = [...metal.matchAll(/struct (\w+)/g)].map((m) => m[1]).join("|") || "-";
  const lists = {};
  let body = metal
    .replace(/^constant uint (\w+)\[(\d+)\] = \{([^}]*)\};$/gm, (whole, name, n, all) => {
      if (n <= LONG) return whole;
      lists[name] = all.split(",").map(Number);
      return `uniform highp usampler2D ${name}_AT;\nuint ${name}(uint i) { return texelFetch(${name}_AT, ivec2(int(i & 63u), int(i >> 6)), 0).r; }`;
    })
    .replace(/^static /gm, "")
    .replace(/\bconstant /g, "const ")
    .replace(/\bthread const float4 \*(\w+)/g, "vec4 $1[4]")
    .replace(/\bthread const (\w+) &/g, "$1 ")
    .replace(/\bthread (\w+) &/g, "inout $1 ")
    // A page has no small numbers of its own.
    .replace(/(\d)h\b/g, "$1")
    .replace(/\bhalf([234])?\b/g, "float$1")
    .replace(/\bfloat([234])\b/g, "vec$1")
    .replace(/\buint([234])\b/g, "uvec$1")
    .replace(/\bint([234])\b/g, "ivec$1")
    .replace(/\bunpack_unorm4x8_to_float\(/g, "four_of(")
    // Lists and structs are made by the name of what they are.
    .replace(/\b(\w+) (\w+)\[(\d+)\] = \{([^}]*)\}/g, (_, type, name, n, all) => {
      const each = type === "uint" ? all.replace(/\b(\d+)\b(?!u)/g, "$1u") : all;
      return `${type} ${name}[${n}] = ${type}[${n}](${each})`;
    })
    .replace(new RegExp(`\\b(${structs}) (\\w+) = \\{([^}]*)\\}`, "g"), "$1 $2 = $1($3)")
    .replace(new RegExp(`^(${structs}) \\w+\\([^]*?^\\}`, "gm"), (whole, type) =>
      whole.replace(/\breturn \{([^}]*)\}/g, `return ${type}($1)`),
    )
    .replace(/\batan2\(/g, "atan(")
    // Taken there: a word of the language, a function of its own, and one that is only sure from the lower edge to the higher.
    .replace(/\bout\b/g, "sum_out")
    .replace(/\ball\(/g, "all_of(")
    .replace(/\bsmoothstep\(/g, "eased(");
  for (const name of Object.keys(lists))
    body = body.replace(new RegExp(`\\b${name}\\[([^\\]]*)\\]`, "g"), `${name}($1)`);
  const code = `#version 300 es
precision highp float;
precision highp int;
uniform vec4 values[4];
uniform vec2 size, corner;
uniform float scale, time;
out vec4 ink;
vec4 four_of(uint c) { return vec4(c & 255u, (c >> 8) & 255u, (c >> 16) & 255u, c >> 24)/255.0; }
float eased(float a, float b, float x) { float t = clamp((x - a)/(b - a), 0.0, 1.0); return t*t*(3.0 - 2.0*t); }
${body}
void main() { ink = shade(vec2(gl_FragCoord.x - corner.x, corner.y - gl_FragCoord.y)/scale, size, scale, time, values); }
`;
  return { code, lists };
};

for (const name of new Set([...arms.keys(), ...Object.keys(NOT_ON_A_PAGE)]))
  if (!slots.has(name)) throw Error(`${name}: ui/kit has no such slot`);
const shades = {};
for (const [name, slot] of slots)
  if (!NOT_ON_A_PAGE[name]) shades[slot] = { name, ...glslOf(metalOf(name)) };
writeFileSync(
  to,
  `// Written by scripts/lib/page-shade.mjs.\nexport default ${JSON.stringify(shades)}\n`,
);
