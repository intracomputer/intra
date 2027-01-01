/* The places in the field that the page takes you to. */
import {
  clamp,
  flower,
  type Ink,
  LEAF,
  live,
  mix,
  petalOf,
  type Point,
  program,
  random,
  small,
  Spring,
  stage,
  STILL,
} from "./field";

/** Seen from above: every flower is our mark, turning slowly, and a breeze opens and closes them as it passes. */
export function above(canvas: HTMLCanvasElement) {
  const next = random(5);
  const inks: Ink[] = ["white", "lilac", "peach", "white", "pink", "sky"];
  const flowers: {
    x: number;
    y: number;
    size: number;
    angle: number;
    turn: number;
    ink: Ink;
    open: Spring;
  }[] = [];
  for (let i = 0; i < 2600 && flowers.length < 150; i++) {
    const size = mix(16, 58, next() ** 1.7);
    const x = next() * 1500;
    const y = next() * 1300;
    if (flowers.some((one) => Math.hypot(one.x - x, one.y - y) <= (one.size + size) * 0.93))
      continue;
    flowers.push({
      x,
      y,
      size,
      angle: next() * 6.28,
      turn: (next() < 0.5 ? -1 : 1) * mix(0.03, 0.09, next()),
      ink: inks[(next() * inks.length) | 0],
      open: new Spring(0.7, 14, 6),
    });
  }
  stage(canvas, (g, { w, h, t, dt, hand }) => {
    const spread = Math.max(1, w / 1500);
    for (const one of flowers) {
      const x = one.x * spread;
      if (one.y - one.size > h || x - one.size > w) continue;
      const near = hand.force * Math.exp(-((x - hand.x) ** 2 + (one.y - hand.y) ** 2) / 26000);
      const open = clamp(
        0.72 + 0.3 * Math.sin(x * 0.0042 + one.y * 0.0031 - t * 0.8) + near * 0.5,
        0.3,
        1.04,
      );
      flower(g, one.ink, x, one.y, one.size * (1 + near * 0.12), {
        open: STILL ? open : one.open.to(open, dt),
        turn: one.angle + t * one.turn,
        full: one.size * 1.12,
      });
    }
  });
}

/** Petals on the wind: each one turns over as it goes. */
export function blown(canvas: HTMLCanvasElement) {
  const next = random(8);
  const inks: Ink[] = ["white", "iris", "lilac", "peach", "pink", "iris"];
  const petals = Array.from({ length: 34 }, () => ({
    x: next(),
    y: next(),
    size: mix(16, 62, next() ** 2),
    speed: mix(46, 120, next()),
    angle: next() * 6.28,
    turn: mix(-0.7, 0.7, next()),
    flip: mix(0.5, 1.2, next()),
    phase: next() * 6.28,
    ink: inks[(next() * inks.length) | 0],
  })).sort((a, b) => a.size - b.size);
  stage(canvas, (g, { w, h, t, density }) => {
    for (const one of petals) {
      const x = ((one.x * (w + 260) + t * one.speed * (0.6 + one.size / 70)) % (w + 260)) - 130;
      const wave = Math.sin(x * 0.006 + one.phase);
      const { image, length } = petalOf(one.ink, one.size * density);
      const scale = one.size / length;
      const flat = Math.abs(Math.cos(t * one.flip + one.phase));
      g.save();
      g.translate(x, h * (0.27 + one.y * 0.68) + wave * 30 + Math.sin(t * 0.5 + one.phase) * 10);
      g.rotate(one.angle + t * one.turn * 0.6 + wave * 0.5);
      g.scale(mix(0.16, 1, flat), 1);
      g.globalAlpha = mix(0.72, 1, flat);
      g.drawImage(
        image,
        (-image.width * scale) / 2,
        (-image.height * scale) / 2,
        image.width * scale,
        image.height * scale,
      );
      g.restore();
    }
  });
}

const VERTEX = `precision highp float;
attribute vec2 home, aim;
attribute vec4 s;
uniform vec2 r, mid, src, foot;
uniform vec3 m, c0, c1, c2;
uniform float t, d, k, z, day, loose, gone, yaw;
varying vec4 c;

float q(float x) { x = clamp(x, 0., 1.); return x * x * x * (x * (x * 6. - 15.) + 10.); }

void main() {
  /* W: where it drifts. T: its place in the flower, or on the stem. e: how far it has come from one to the other. */
  vec2 W = vec2(home.x * r.x + sin(t * .21 * (.5 + s.x) + s.y * 40.) * 38., home.y * r.y + cos(t * .17 * (.5 + s.y) + s.x * 40.) * 30.);
  float free = step(1. - loose, s.x), e = q(k * 1.7 - s.x * .7) * (1. - free), D = length(aim), stem = step(1.5, aim.x), let_go = 1.;
  if (day > .5) {
    let_go = 1. - pow(1. - clamp(gone - s.w * .35, 0., 1.), 4.);
    W = mix(src + vec2(cos(s.y * 6.28), sin(s.y * 6.28)) * s.z * z * .2, W, let_go);
  }
  vec2 T = mid + vec2(aim.x * cos(yaw), aim.y) * z * (1. + .012 * sin(t * .9)) * (1. + .09 * aim.x * sin(yaw));
  if (stem > .5) {
    float j = aim.x - 2.;
    vec2 C = vec2(mix(foot.x, mid.x, .05) - (foot.x - mid.x) * .3, mix(foot.y, mid.y, .6));
    T = (1. - j) * (1. - j) * foot + 2. * (1. - j) * j * C + j * j * mid + vec2(aim.y, 0.);
    D = 1.;
  }
  T += vec2(sin(t * 1.1 + s.z * 50.), cos(t * .9 + s.w * 50.)) * mix(1.3, .8, day);
  vec2 v = T - W, P = mix(W, T, e) + vec2(-v.y, v.x) * (s.y - .5) * .55 * sin(3.14159 * e);
  vec2 o = P - m.xy;
  P += normalize(o + .001) * exp(-dot(o, o) / 9000.) * 34. * m.z;

  float w = .62 + .38 * sin(t * (.7 + s.z) + s.w * 40.), a = mix((.2 + .55 * s.w) * w, .5 + .5 * w, e);
  vec3 C = mix(mix(c2, vec3(1.), s.z * .5), mix(c0, c2, smoothstep(.12, .72, D)), e);
  if (day > .5) {
    C = mix(s.z < .4 ? c0 : s.z < .7 ? c1 : c2, mix(mix(c0, c1, smoothstep(.06, .4, D)), c2, smoothstep(.36, .8, D)), e);
    a = mix((.2 + .4 * s.w) * w * smoothstep(.03, .4, let_go) * (1. - free * .35), .72 + .28 * w, e) * (1. - stem * .35);
    a *= smoothstep(r.y, r.y - 24., P.y) * mix(smoothstep(0., 60., P.x), 1., e);
  }
  c = vec4(C, a);
  gl_Position = vec4(P.x / r.x * 2. - 1., 1. - P.y / r.y * 2., 0., 1.);
  gl_PointSize = d * mix(1.6 + s.z * 3.4, 1.7 + s.z * 2.1, e) * mix(1., .86, day);
}`;

const FRAGMENT = `precision highp float;
varying vec4 c;
uniform float day;
void main() {
  float a = c.a * (1. - smoothstep(.35, 1., length(gl_PointCoord - .5) * 2.));
  gl_FragColor = vec4(c.rgb * a, a * mix(.4, 1., day));
}`;

/** Where the lights of one flower go: thick on the edges of our mark, thin inside, and by day some along a stem. */
function places(counts: number[], stems: boolean) {
  const side = 360;
  const half = side / 2;
  const g = new OffscreenCanvas(side, side).getContext("2d", { willReadFrequently: true })!;
  const leaf = new Path2D(LEAF);
  g.translate(half, half);
  g.scale(side / 210, side / 210);
  for (let i = 0; i < 3; i++) {
    g.fillStyle = "#500";
    g.fill(leaf);
    g.lineWidth = 3.4;
    g.strokeStyle = "#f00";
    g.stroke(leaf);
    g.rotate((Math.PI * 2) / 3);
  }
  const { data } = g.getImageData(0, 0, side, side);
  const next = random(77);
  const lights: number[] = [];
  const add = (x: number, y: number) =>
    lights.push(next() * 1.1 - 0.05, next(), x, y, next(), next(), next(), next());
  for (const count of counts) {
    const end = lights.length / 8 + count;
    if (stems) for (let i = 0; i < count / 10; i++) add(2 + next(), (next() - 0.5) * 2.6);
    while (lights.length / 8 < end) {
      const [x, y] = [next() * side, next() * side].map(Math.floor);
      const thick = data[(y * side + x) * 4];
      const [a, b] = [x, y].map((v) => ((v - half) / half) * 1.05);
      const inside = 0.2 + 0.8 * Math.max(0, 1 - Math.hypot(a, b) / 0.42);
      if (thick && next() <= (thick > 200 ? 1 : inside)) add(a, b);
    }
  }
  return new Float32Array(lights);
}

export interface Spot {
  x: number;
  y: number;
  /** How far its petals reach. */
  reach: number;
  /** By day: when and where its lights are let go, where its stem starts, and its colours from the middle out. */
  day?: { at: number; from: Point; foot: Point; inks: [string, string, string] };
}

const NIGHT = ["#ffdec4", "#ffdec4", "#8f90ff"];

/** Lights come together into flowers; the hand scatters them. `ready` says when they come. */
export function swarm(
  canvas: HTMLCanvasElement,
  spots: (w: number, h: number) => Spot[],
  {
    counts,
    loose = 0,
    seconds,
    ready,
  }: {
    counts: number[];
    loose?: number;
    seconds: number;
    ready: (spot: Spot, t: number, place: DOMRect) => boolean;
  },
) {
  const g = canvas.getContext("webgl", {
    premultipliedAlpha: true,
    preserveDrawingBuffer: STILL,
    antialias: false,
    depth: false,
  })!;
  const { set, ink, attribute } = program(g, VERTEX, FRAGMENT);
  g.bindBuffer(g.ARRAY_BUFFER, g.createBuffer());
  g.bufferData(g.ARRAY_BUFFER, places(counts, loose > 0), g.STATIC_DRAW);
  attribute("home", 2, 32, 0);
  attribute("aim", 2, 32, 8);
  attribute("s", 4, 32, 16);
  g.enable(g.BLEND);
  g.blendFunc(g.ONE, g.ONE_MINUS_SRC_ALPHA);
  g.clearColor(0, 0, 0, 0);
  set("loose", loose);
  const come = counts.map(() => 0);
  live(canvas, ({ w, h, density, t, dt, hand, place, fresh }) => {
    if (fresh) g.viewport(0, 0, canvas.width, canvas.height);
    g.clear(g.COLOR_BUFFER_BIT);
    set("r", w, h);
    set("m", hand.x, hand.y, STILL ? 0 : hand.force);
    set("t", t);
    set("d", density);
    let first = 0;
    spots(w, h).forEach((spot, i) => {
      come[i] = STILL
        ? 1
        : clamp(come[i] + (ready(spot, t - i * 0.35, place) ? dt / seconds : -dt / 2));
      set("mid", spot.x, spot.y);
      set("z", spot.reach);
      set("k", come[i]);
      set("day", spot.day ? 1 : 0);
      set("yaw", spot.day ? Math.sin(t * 0.45 + i * 2.1) * 0.5 : 0);
      if (spot.day) {
        set("src", ...spot.day.from);
        set("foot", ...spot.day.foot);
        set("gone", STILL ? 1.4 : Math.max(0, (t - spot.day.at) / 2.2));
      }
      (spot.day?.inks ?? NIGHT).forEach((color, n) => ink(`c${n}`, color));
      g.drawArrays(g.POINTS, first, counts[i]);
      first += counts[i];
    });
  });
}

export const lightsFor = (many: number[], few: number[]) => (small() ? few : many);

/** A little play: the element's `data-k` goes through the steps while it is in sight, then starts over. */
export function play(element: HTMLElement, times: number[], each?: (step: number) => void) {
  let step = 0;
  let clock = 0;
  const set = (n: number) => {
    step = n;
    element.dataset.k = String(n);
    each?.(n);
  };
  const next = () => {
    clock = window.setTimeout(() => {
      set((step + 1) % times.length);
      next();
    }, times[step]);
  };
  set(STILL ? times.length - 1 : 0);
  if (STILL) return;
  new IntersectionObserver(
    ([entry]) => {
      clearTimeout(clock);
      if (entry.isIntersecting) next();
      else set(0);
    },
    { threshold: 0.35 },
  ).observe(element);
}
