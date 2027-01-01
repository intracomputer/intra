/* Our flower field, drawn. The grain is painted on each petal and moves with it; the wind and the springs do the rest. */

export type Paper = CanvasRenderingContext2D | OffscreenCanvasRenderingContext2D;
export type Point = [x: number, y: number];
/** Where the pointer is, already smoothed; `force` is 0 when it is away. */
export interface Hand {
  x: number;
  y: number;
  force: number;
}

export const STILL = matchMedia("(prefers-reduced-motion: reduce)").matches;
export const small = () => innerWidth < 821;
const density = () => Math.min(devicePixelRatio, 2);

export const mix = (a: number, b: number, t: number) => a + (b - a) * t;
export const clamp = (v: number, low = 0, high = 1) => Math.min(high, Math.max(low, v));
export const ease = (t: number) => 1 - (1 - clamp(t)) ** 4;
export const soft = (t: number) => {
  t = clamp(t);
  return t * t * t * (t * (t * 6 - 15) + 10);
};

/** The same numbers every time, so that the field looks the same on each visit. */
export function random(seed: number) {
  let a = (seed * 2654435761) >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/** A value that follows its aim like something with weight. */
export class Spring {
  speed = 0;
  constructor(
    public at = 0,
    private pull = 40,
    private drag = 11,
  ) {}

  to(aim: number, dt: number) {
    const steps = Math.ceil(dt / 0.008);
    for (let n = 0; n < steps; n++) {
      this.speed += (((aim - this.at) * this.pull - this.speed * this.drag) * dt) / steps;
      this.at += (this.speed * dt) / steps;
    }
    return this.at;
  }
}

/* ---------------------------------------------------------------- petals */

/** Where the petals meet, body, far end, edge, shade. */
const INKS = {
  iris: ["#ffe3d0", "#6d6af7", "#9c98ff", "#3f38dc", "#4a43e0"],
  white: ["#ffcfb4", "#ffffff", "#e2deff", "#ffffff", "#c5c0ff"],
  lilac: ["#fff1e8", "#cbc5ff", "#e9e6ff", "#ffffff", "#a49dfb"],
  peach: ["#fffaf4", "#ffb796", "#ffd9c6", "#fff2ea", "#fb8f66"],
  pink: ["#fff6ee", "#f3b4ea", "#fbdcf6", "#ffffff", "#dd86d6"],
  sky: ["#fff6ee", "#9fc2ff", "#d3e3ff", "#ffffff", "#6a97f2"],
};
export type Ink = keyof typeof INKS;

export interface Petal {
  image: ImageBitmap;
  length: number;
  margin: number;
}

/** Half of our mark's petal, 100 long, its foot at 0,0. */
export const LEAF = "M0 0A58 58 0 0 1 0 -100A58 58 0 0 1 0 0Z";
export const rgb = (color: string) => [1, 3, 5].map((i) => parseInt(color.slice(i, i + 2), 16));

export function petal(ink: Ink, length: number, { blur = 0, grain = 1 } = {}): Petal {
  const [core, body, far, edge, shade] = INKS[ink];
  const width = Math.ceil(length * 0.62);
  const margin = Math.ceil(length * 0.05) + blur * 2;
  const canvas = new OffscreenCanvas(width + margin * 2, length + margin * 2);
  const g = canvas.getContext("2d", { willReadFrequently: !blur })!;
  const foot = { x: width / 2 + margin, y: length + margin };
  const scale = length / 100;
  const leaf = new Path2D();
  leaf.addPath(new Path2D(LEAF), new DOMMatrix([scale, 0, 0, scale, foot.x, foot.y]));

  const along = g.createLinearGradient(0, foot.y, 0, margin);
  along.addColorStop(0, core);
  along.addColorStop(0.2, core);
  along.addColorStop(0.56, body);
  along.addColorStop(1, far);
  g.fillStyle = along;
  g.fill(leaf);
  g.save();
  g.clip(leaf);

  const dark = rgb(shade).join();
  const across = g.createLinearGradient(margin, 0, margin + width, 0);
  across.addColorStop(0, `rgba(${dark},.55)`);
  across.addColorStop(0.34, `rgba(${dark},0)`);
  across.addColorStop(0.52, "#ffffff30");
  across.addColorStop(0.56, `rgba(${dark},.22)`);
  across.addColorStop(1, `rgba(${dark},.1)`);
  g.fillStyle = across;
  g.fillRect(0, 0, canvas.width, canvas.height);

  const heart = g.createRadialGradient(foot.x, foot.y, 0, foot.x, foot.y, length * 0.42);
  heart.addColorStop(0, "#fffffff0");
  heart.addColorStop(0.3, core);
  heart.addColorStop(1, `${core}00`);
  g.fillStyle = heart;
  g.fillRect(0, 0, canvas.width, canvas.height);
  g.lineWidth = Math.max(1.5, length * 0.014);
  g.strokeStyle = edge;
  g.stroke(leaf);
  g.restore();

  if (grain && length > 40) {
    const next = random(1);
    const pixels = g.getImageData(0, 0, canvas.width, canvas.height);
    const { data } = pixels;
    const strength = (length < 150 ? 16 : 32) * grain;
    for (let i = 0; i < data.length; i += 4) {
      if (!data[i + 3]) continue;
      const n = next();
      data[i] += (n - 0.5) * strength;
      data[i + 1] += (n - 0.5) * strength;
      data[i + 2] += (n - 0.5) * strength * 0.7;
      if (length > 150 && n > 0.988) data.fill(255, i, i + 3);
    }
    g.putImageData(pixels, 0, 0);
  }
  if (!blur) return { image: canvas.transferToImageBitmap(), length, margin };
  const soften = new OffscreenCanvas(canvas.width, canvas.height);
  const z = soften.getContext("2d")!;
  z.filter = `blur(${blur}px)`;
  z.drawImage(canvas, 0, 0);
  return { image: soften.transferToImageBitmap(), length, margin };
}

const SIZES = [24, 48, 96, 190, 380, 700];
const shelf = new Map<string, Petal>();

/** A petal at least this large, in real pixels, painted once. */
export function petalOf(ink: Ink, pixels: number, look: { blur?: number; grain?: number } = {}) {
  const length = SIZES.find((size) => size >= pixels) ?? 700;
  const key = `${ink} ${length} ${look.blur ?? 0}`;
  let one = shelf.get(key);
  if (!one) shelf.set(key, (one = petal(ink, length, look)));
  return one;
}

export interface Bloom {
  /** 0 is a bud, 1 is our mark. One number, or one for each petal. */
  open?: number | number[];
  turn?: number;
  /** Squashes it, as one seen from the side. */
  tilt?: number;
  alpha?: number;
  /** How large it gets, so that its petals are painted once. */
  full?: number;
  look?: { blur?: number; grain?: number };
}

const BUD = [0, 27, -27];
const OPEN = [0, 120, -120];

export function flower(
  g: Paper,
  ink: Ink,
  x: number,
  y: number,
  size: number,
  { open = 1, turn = 0, tilt = 1, alpha = 1, full = size, look }: Bloom = {},
) {
  const { image, length, margin } = petalOf(ink, full * density(), look);
  const scale = size / length;
  const width = image.width * scale;
  const height = image.height * scale;
  g.save();
  g.translate(x, y);
  g.scale(1, tilt);
  g.rotate(turn);
  g.globalAlpha = alpha;
  for (const i of [0, 1, 2]) {
    const o = typeof open === "number" ? open : open[i];
    g.save();
    g.rotate((mix(BUD[i], OPEN[i], o) * Math.PI) / 180);
    g.scale(mix(0.62, 1, o), mix(0.86, 1, o));
    g.drawImage(image, -width / 2, -height + margin * scale, width, height);
    g.restore();
  }
  g.restore();
}

/* ------------------------------------------------------------ the clock */

export interface Frame {
  w: number;
  h: number;
  /** Real pixels in one of the page's. */
  density: number;
  t: number;
  dt: number;
  hand: Hand;
  /** Where the canvas starts in its section. */
  from: Point;
  /** Where it is on the screen. */
  place: DOMRect;
  /** Its size changed, or it comes back into sight. */
  fresh: boolean;
}

const pointer = { x: -9e3, y: -9e3 };
addEventListener(
  "pointermove",
  (event) => ((pointer.x = event.clientX), (pointer.y = event.clientY)),
  { passive: true },
);

/** Draws while the canvas is in sight. With less motion asked for, it draws once. */
export function live(
  canvas: HTMLCanvasElement,
  draw: (frame: Frame) => void,
  from: () => Point = () => [0, 0],
) {
  let seen = false;
  let next = 0;
  let t = 0;
  let last = 0;
  const hand: Hand = { x: -9e3, y: -9e3, force: 0 };
  const tick = (now: number) => {
    const w = canvas.clientWidth;
    const h = canvas.clientHeight;
    if (w && h) {
      const d = density();
      const width = Math.round(w * d);
      const height = Math.round(h * d);
      const resized = canvas.width !== width || canvas.height !== height;
      if (resized) Object.assign(canvas, { width, height });
      const fresh = resized || !last;
      const dt = last ? Math.min(0.05, (now - last) / 1000) : 0.016;
      last = now;
      t = STILL ? 60 : t + dt;
      const place = canvas.getBoundingClientRect();
      const [left, top] = from();
      const x = pointer.x - place.left + left;
      const y = pointer.y - place.top + top;
      const inside = x > left - 60 && y > top - 60 && x < left + w + 60 && y < top + h + 60;
      if (inside) {
        const step = hand.force < 0.01 ? 1 : 1 - Math.exp(-dt * 9);
        hand.x += (x - hand.x) * step;
        hand.y += (y - hand.y) * step;
      }
      hand.force += ((inside ? 1 : 0) - hand.force) * (1 - Math.exp(-dt * 5));
      draw({ w, h, density: d, t, dt, hand, from: [left, top], place, fresh });
    }
    if (seen && !STILL) next = requestAnimationFrame(tick);
  };
  new IntersectionObserver(([entry]) => {
    seen = entry.isIntersecting;
    cancelAnimationFrame(next);
    last = 0;
    if (seen) next = requestAnimationFrame(tick);
  }).observe(canvas);
  if (STILL) new ResizeObserver(() => requestAnimationFrame(tick)).observe(canvas);
}

/** The same, on paper. */
export function stage(
  canvas: HTMLCanvasElement,
  draw: (g: Paper, frame: Frame) => void,
  from?: () => Point,
) {
  const g = canvas.getContext("2d")!;
  live(
    canvas,
    (frame) => {
      g.setTransform(frame.density, 0, 0, frame.density, 0, 0);
      g.clearRect(0, 0, frame.w, frame.h);
      g.translate(-frame.from[0], -frame.from[1]);
      draw(g, frame);
    },
    from,
  );
}

/** A program of the graphics chip. What is wrong in it is said, never drawn as nothing. */
export function program(g: WebGLRenderingContext, vertex: string, fragment: string) {
  const made = g.createProgram()!;
  for (const [kind, source] of [
    [g.VERTEX_SHADER, vertex],
    [g.FRAGMENT_SHADER, fragment],
  ] as const) {
    const shader = g.createShader(kind)!;
    g.shaderSource(shader, source);
    g.compileShader(shader);
    if (!g.getShaderParameter(shader, g.COMPILE_STATUS))
      throw new Error(g.getShaderInfoLog(shader) ?? "shader");
    g.attachShader(made, shader);
  }
  g.linkProgram(made);
  if (!g.getProgramParameter(made, g.LINK_STATUS))
    throw new Error(g.getProgramInfoLog(made) ?? "program");
  g.useProgram(made);
  const places = new Map<string, WebGLUniformLocation | null>();
  const at = (name: string) => {
    if (!places.has(name)) places.set(name, g.getUniformLocation(made, name));
    return places.get(name)!;
  };
  return {
    at,
    /** One to four numbers. */
    set: (name: string, ...values: number[]) =>
      (
        g[`uniform${values.length as 1 | 2 | 3 | 4}fv`] as (
          place: WebGLUniformLocation,
          values: number[],
        ) => void
      ).call(g, at(name), values),
    ink: (name: string, color: string) =>
      g.uniform3fv(
        at(name),
        rgb(color).map((value) => value / 255),
      ),
    attribute(name: string, size: number, stride = 0, offset = 0) {
      const place = g.getAttribLocation(made, name);
      g.enableVertexAttribArray(place);
      g.vertexAttribPointer(place, size, g.FLOAT, false, stride, offset);
    },
  };
}

/* ------------------------------------------------------- wind, air, ground */

/** Slow waves that cross the field together. */
export const wind = (x: number, y: number, t: number) =>
  0.11 * Math.sin(x * 0.0052 + y * 0.002 - t * 1.05) +
  0.05 * Math.sin(x * 0.0121 - y * 0.004 - t * 1.7 + 2) +
  0.03 * Math.sin(t * 0.43 + x * 0.002);

/* Grains that stay where they are, and light that moves behind them. */
const AIR = `precision highp float;
uniform sampler2D s;
uniform vec2 r;
uniform float t, d, grow;
uniform vec4 ray, halo;
uniform vec3 c0, c1, c2;
const float cell = 2.2;

float h(vec2 p) { vec3 q = fract(vec3(p.xyx) * .1031); q += dot(q, q.yzx + 33.33); return fract((q.x + q.y) * q.z); }
float n(float x) { float i = floor(x), f = fract(x); f = f * f * f * (f * (f * 6. - 15.) + 10.); return mix(h(vec2(i, 3.)), h(vec2(i + 1., 3.)), f); }

vec4 light(vec2 p) {
  vec4 o = texture2D(s, p * d / r);
  if (ray.z > 0.) {
    float x = (p.x - ray.x) / ray.z, u = (ray.y - p.y) / ray.w;
    if (u > -.02) {
      float e = 1. - smoothstep(0., 1., abs(x));
      float k = n(x * 76. + t * .11) * .6 + n(x * 211. - t * .17) * .4;
      float tall = (.28 + .72 * n(x * 17. + 3. + t * .08)) * e * grow + .001;
      float y = smoothstep(.46, .84, k) * (1. - smoothstep(tall * .1, tall, u)) * e * .9;
      float g = exp(-x * x * 5. - u * u * 4.2) * .8 * grow;
      float a = clamp(g + y * (1. - g * .3), 0., 1.);
      vec3 c = mix(c0, c1, smoothstep(0., .36, u + abs(x) * .45));
      c = mix(c, c2, smoothstep(.22, .72, u + abs(x) * .55));
      c = mix(c, c2, y * .65 * smoothstep(0., .25, u));
      o += vec4(c * a, a) * (1. - o.a);
    }
  }
  if (halo.z > 0.) {
    float q = length(p - halo.xy) / halo.z, a = exp(-q * q * 1.6) * halo.w;
    o += vec4(mix(c0, c1, smoothstep(.1, 1.1, q)) * a, a) * (1. - o.a);
  }
  return o;
}

void main() {
  vec2 p = vec2(gl_FragCoord.x, r.y - gl_FragCoord.y) / d, i = floor(p / cell);
  float a1 = h(i), a2 = h(i + 71.3), a3 = h(i + 13.7);
  vec2 o = (i + .5 + (vec2(a2, a3) - .5) * .8) * cell;
  vec4 c = light(o), q = light(p);
  float a = c.a;
  float z = step(.012, a) * smoothstep(-.05, .05, a * 1.04 - a1) * (1. - smoothstep(cell * .3, cell * .3 + .7, distance(p, o)));
  float f = pow(q.a, 1.6);
  vec3 g = c.rgb / max(a, .001), b = q.rgb / max(q.a, .001) + (a3 - .5) * .07;
  g = mix(g, vec3(1.), step(.986, a2) * step(.6, a) * (.35 + .35 * sin(t * 1.3 + a3 * 50.)));
  float A = max(f, z * min(1., a * 1.6 + .2));
  gl_FragColor = vec4(clamp(mix(b, g, z), 0., 1.) * A, A);
}`;

export interface Light {
  /** Draws what doesn't move again when this changes. */
  key?: number;
  /** Which parts aren't covered: x, y, w, h. */
  seen?: [number, number, number, number][];
  /** Middle, foot, half its width, height. */
  ray?: [number, number, number, number];
  /** Middle, how far, how strong. */
  halo?: [number, number, number, number];
  grow?: number;
}

const DAWN = ["#ffd3bd", "#f2b2e6", "#6f6cf6"];

/** `paint` draws what doesn't move, once for each size; `look` says where the light is. */
export function air(
  canvas: HTMLCanvasElement,
  paint: (g: Paper, w: number, h: number) => void,
  look?: (w: number, h: number, t: number) => Light,
) {
  const g = canvas.getContext("webgl", {
    premultipliedAlpha: true,
    preserveDrawingBuffer: STILL,
    antialias: false,
    depth: false,
  })!;
  const { set, ink, attribute } = program(
    g,
    "attribute vec2 a; void main() { gl_Position = vec4(a, 0, 1); }",
    AIR,
  );
  g.bindBuffer(g.ARRAY_BUFFER, g.createBuffer());
  g.bufferData(g.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), g.STATIC_DRAW);
  attribute("a", 2);
  g.bindTexture(g.TEXTURE_2D, g.createTexture());
  for (const side of [g.TEXTURE_WRAP_S, g.TEXTURE_WRAP_T])
    g.texParameteri(g.TEXTURE_2D, side, g.CLAMP_TO_EDGE);
  g.texParameteri(g.TEXTURE_2D, g.TEXTURE_MIN_FILTER, g.LINEAR);
  g.pixelStorei(g.UNPACK_PREMULTIPLY_ALPHA_WEBGL, true);
  g.clearColor(0, 0, 0, 0);
  DAWN.forEach((color, i) => ink(`c${i}`, color));

  let seen = false;
  let next = 0;
  let t = 0;
  let last = 0;
  let key = "";
  const tick = (now: number) => {
    const w = canvas.clientWidth;
    const h = canvas.clientHeight;
    // Slow light: 30 times a second is enough, and leaves the rest to the flowers.
    if (w && h && (!last || now - last > 30)) {
      const d = look ? Math.min(density(), 1.5) : density();
      t = STILL ? 60 : t + (last ? Math.min(0.07, (now - last) / 1000) : 0.016);
      last = now;
      const width = Math.round(w * d);
      const height = Math.round(h * d);
      const light = look?.(w, h, t) ?? {};
      const fresh = key !== (key = `${width}x${height} ${light.key}`);
      if (fresh) {
        Object.assign(canvas, { width, height });
        g.viewport(0, 0, width, height);
        const still = new OffscreenCanvas(w, h);
        paint(still.getContext("2d")!, w, h);
        g.texImage2D(g.TEXTURE_2D, 0, g.RGBA, g.RGBA, g.UNSIGNED_BYTE, still);
      }
      if (fresh || look) {
        set("r", width, height);
        set("t", t);
        set("d", d);
        set("grow", light.grow ?? 1);
        set("ray", ...(light.ray ?? [0, 0, 0, 0]));
        set("halo", ...(light.halo ?? [0, 0, 0, 0]));
        g.clear(g.COLOR_BUFFER_BIT);
        g.enable(g.SCISSOR_TEST);
        for (const [x, y, a, b] of light.seen ?? [[0, 0, w, h]]) {
          g.scissor(
            Math.round(x * d),
            Math.round(height - (y + b) * d),
            Math.round(a * d),
            Math.round(b * d),
          );
          g.drawArrays(g.TRIANGLES, 0, 3);
        }
        g.disable(g.SCISSOR_TEST);
      }
    }
    if (seen && look && !STILL) next = requestAnimationFrame(tick);
  };
  new IntersectionObserver(([entry]) => {
    seen = entry.isIntersecting;
    cancelAnimationFrame(next);
    last = 0;
    if (seen) next = requestAnimationFrame(tick);
  }).observe(canvas);
  new ResizeObserver(() => requestAnimationFrame(tick)).observe(canvas);
}

/** The ground: a crest, lit at its edge, that comes apart into grains under `fade`. */
export function ground(
  g: Paper,
  w: number,
  h: number,
  top: (x: number) => number,
  colors: [string, string, string],
  fade = h,
  rim = "#fff1e6",
) {
  let high = h;
  for (let i = 0; i <= 24; i++) high = Math.min(high, top((i / 24) * w));
  const end = clamp((fade - high) / (h - high));
  const fill = g.createLinearGradient(0, high, 0, h);
  fill.addColorStop(0, colors[0]);
  fill.addColorStop(end * 0.4, colors[1]);
  fill.addColorStop(end * 0.8, colors[2]);
  const away: [number, string][] = [
    [0, "ff"],
    [0.2, "e0"],
    [0.42, "a4"],
    [0.64, "5c"],
    [0.84, "1e"],
    [1, "00"],
  ];
  for (const [at, alpha] of end < 0.98 ? away : ([[1, "ff"]] as [number, string][]))
    fill.addColorStop(mix(end, 1, at), colors[2] + alpha);
  const line = () => {
    g.beginPath();
    g.moveTo(-12, top(-12));
    for (let x = 0; x <= w + 12; x += 12) g.lineTo(x, top(x));
  };
  line();
  g.lineTo(w + 12, h + 9);
  g.lineTo(-12, h + 9);
  g.fillStyle = fill;
  g.fill();
  line();
  g.strokeStyle = rim;
  g.lineWidth = 2.2;
  g.stroke();
}

/* --------------------------------------------------------------- meadow */

const MIXED: Ink[] = ["white", "white", "lilac", "peach", "white", "pink"];

/** Flowers that stand on the ground: small far away, large close by, some still closed, leaning with the wind and away from the hand. */
export function meadow({ count, seed }: { count: number; seed: number }) {
  const next = random(seed);
  const flowers = Array.from({ length: count }, (_, i) => {
    const depth = (i / count) ** 1.25;
    return {
      depth,
      x: next(),
      size: mix(5, 37, depth) * mix(0.6, 1.3, next()),
      ink: MIXED[(next() * MIXED.length) | 0],
      open: next() < 0.2 ? mix(0.05, 0.4, next()) : 1,
      tilt: mix(0.68, 1, next()),
      turn: (next() - 0.5) * 0.5,
      alpha: mix(0.86, 1, next()),
      lean: new Spring(0, 26, 6.5),
      opening: new Spring(0, 20, 8),
    };
  });
  return (
    g: Paper,
    w: number,
    h: number,
    { t, dt, hand }: Frame,
    {
      top,
      fade,
      clear,
    }: {
      top: (x: number) => number;
      fade: number;
      clear: (x: number, y: number, size: number) => boolean;
    },
  ) => {
    for (const one of small() ? flowers.filter((_, i) => i % 5 < 2) : flowers) {
      const x = one.x * w;
      const crest = top(x) + 7;
      const y = crest + one.depth * (h - crest) * 0.95;
      const up = ease((t - 0.3 - Math.abs(one.x - 0.9) * 0.9 - one.depth * 0.35) / 1.4);
      if (up <= 0 || clear(x, y, one.size)) continue;
      const dx = x - hand.x;
      const dy = y - hand.y;
      const near = hand.force * Math.exp(-(dx * dx + dy * dy) / 15000);
      const lean = STILL
        ? wind(x, y, t)
        : one.lean.to(wind(x, y, t) + near * clamp(dx / 70, -1, 1) * 0.55, dt);
      const open = STILL ? one.open : one.opening.to(clamp(one.open + near * 0.9), dt);
      const size = one.size * up;
      flower(g, one.ink, x + lean * size * 0.7, y, size, {
        open: open * mix(0.3, 1, up),
        turn: one.turn + lean * 1.5,
        tilt: one.tilt,
        full: one.size,
        alpha: one.alpha * (1 - Math.max(0, (y - fade) / (h - fade)) * 0.92),
      });
    }
  };
}

/** Every petal of the meadow is painted before the first one opens. */
export const prepare = () =>
  MIXED.forEach((ink) => [24, 48, 96].forEach((size) => petalOf(ink, size)));
