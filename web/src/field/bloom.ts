/* The tall flower, with depth: three curved petals on a stem, lit from the upper left. */
import { clamp, ease, live, mix, program, soft, Spring, STILL } from "./field";

const VERTEX = `precision highp float;
attribute vec3 a;
uniform vec2 r, F, C, E, H;
uniform float d, size, t, grown;
uniform vec3 op;
uniform mat3 R;
varying vec3 N, q;

/* Half as wide as our mark's petal, at v of its length. */
float wide(float v) { return max(0., sqrt(max(0., .3364 - (v - .5) * (v - .5))) - .2939); }

/* A point of petal i, o open: it bends along its length, and its edges come up. */
vec3 petal(float u, float v, float i, float o) {
  float th = mix(.5, 1.17, o), ka = mix(-1.05, .6, o);
  ka = abs(ka) < .02 ? .02 : ka;
  float T = th + ka * v, x = (cos(th) - cos(T)) / ka, z = (sin(T) - sin(th)) / ka, w = wide(v);
  float s = u * w * mix(.86, 1.06, o), l = i * 2.0944 + (1. - o) * v * .7;
  float c = mix(1.3, .62, o) * u * u * w + .02 * o * sin(v * 8. + i * 2. + t * .7) * u * u * u - .035 * exp(-u * u * 26.) * sin(3.14 * v) * o;
  x -= cos(T) * c;
  z += sin(T) * c;
  return vec3(x * sin(l) + s * cos(l), x * cos(l) - s * sin(l), z);
}

/* The stem, from its foot F to its end E, and which way it goes. */
vec2 stem(float k) { return (1. - k) * (1. - k) * F + 2. * (1. - k) * k * C + k * k * E; }
vec2 along(float k) { return normalize(2. * (1. - k) * (C - F) + 2. * k * (E - C) + vec2(0., -.001)); }

void put(vec2 p, float z) { gl_Position = vec4(p.x / r.x * 2. - 1., 1. - p.y / r.y * 2., -z * .2, 1.); }
void putOnHead(vec3 p) { put(H + vec2(p.x, -p.y) * size / (1. - p.z * .16), p.z + .02); }

void main() {
  float u = a.x, v = a.y, i = a.z;
  q = a;
  gl_PointSize = 1.;
  if (i < 2.5) {
    float o = i < .5 ? op.x : i < 1.5 ? op.y : op.z, vv = clamp(v, .02, .98), e = .012;
    vec3 m = petal(u, vv, i, o);
    N = normalize(R * cross(petal(u + e, vv, i, o) - m, petal(u, vv + e, i, o) - m));
    putOnHead(R * petal(u, v, i, o));
  } else if (i < 4.5) {
    float side = i < 3.5 ? 1. : -1., k = i < 3.5 ? .34 : .8;
    float l = size * (i < 3.5 ? 1.25 : .5) * smoothstep(k, k + .16, grown);
    float b = side * (.42 + v * .85 + .05 * sin(t * .8 + i));
    vec2 T = along(k), D = T * cos(b) + vec2(-T.y, T.x) * sin(b), Y = vec2(-D.y, D.x);
    N = normalize(vec3(Y.x * u, -Y.y * u, .8));
    put(stem(k) + D * v * l + Y * u * wide(v) * .72 * l, -.5 + v * .1);
  } else if (i < 5.5) {
    float k = v * grown;
    vec2 T = along(k), X = vec2(-T.y, T.x);
    N = normalize(vec3(X.x * u, -X.y * u, sqrt(max(.04, 1. - u * u))));
    put(stem(k) + X * u * size * mix(.0184, .0135, k), -.42);
  } else {
    float outer = step(.5, v), y = mix(.02, .07, outer) * op.x, angle = u * 2.0944 + v;
    N = vec3(0., 0., 1.);
    putOnHead(R * vec3(sin(angle) * y, cos(angle) * y, mix(.17, .12, outer) * mix(.5, 1., op.x)));
    gl_PointSize = d * size * mix(.05, .036, outer) * smoothstep(.45, .9, op.x);
  }
}`;

const FRAGMENT = `precision highp float;
varying vec3 N, q;
uniform float d;
const vec3 core = vec3(1., .87, .77), rose = vec3(.95, .62, .88);
const vec3 body = vec3(.404, .392, .973), far = vec3(.667, .651, 1.), dark = vec3(.239, .212, .839), lit = vec3(.925, .902, 1.);

float h(vec2 p) { vec3 q = fract(vec3(p.xyx) * .1031); q += dot(q, q.yzx + 33.33); return fract((q.x + q.y) * q.z); }

void main() {
  float u = q.x, v = q.y, i = q.z, s = N.z < 0. ? -1. : 1.;
  vec3 n = normalize(N) * s, c;
  float f = dot(n, normalize(vec3(-.5, .62, .6))) * .5 + .5, z = h(floor(gl_FragCoord.xy / d * 1.25) + i * 7.);
  if (i < 2.5) {
    c = mix(dark, mix(body, far, smoothstep(.4, 1., v)), smoothstep(.34, .86, f));
    c = mix(c, lit, smoothstep(.84, 1., f) * .62);
    c = mix(c, mix(body, dark, .45), s < 0. ? .55 : 0.);
    c -= .05 * smoothstep(.75, 1., abs(fract(u * 4.5 + .5) - .5) * 2.) * (1. - v) * smoothstep(.1, .35, v);
    c = mix(c, lit, exp(-u * u * 90.) * .3 * smoothstep(1., .3, v));
    c = mix(c, rose * mix(.82, 1.06, f), exp(-pow((v - .27) / .2, 2.)) * (s < 0. ? .3 : .72));
    c = mix(c, core, exp(-v * v * 17. - u * u * v * 1.5) * (s < 0. ? .4 : 1.));
    c = mix(c, vec3(1., .97, .93), exp(-v * v * 90.) * .8);
    c = mix(c, lit, pow(1. - abs(n.z), 3.) * .5);
    c = mix(c, dark, smoothstep(.93, 1., abs(u)) * .4 * smoothstep(0., .3, v));
  } else if (i < 4.5) {
    c = mix(dark, far, smoothstep(-1., .8, u * .8 + n.y * .4) * .9);
    c = mix(c, core, .75 * exp(-v * v * 26.));
    c = mix(c, lit, exp(-u * u * 160.) * .4);
  } else if (i < 5.5) {
    c = mix(dark, far, smoothstep(.35, 1., f) * .8);
  } else {
    vec2 o = gl_PointCoord - .5;
    float e = length(o);
    if (e > .5) discard;
    c = mix(vec3(1., .93, .82), vec3(.98, .6, .4), smoothstep(-.1, .62, e + dot(o, vec2(.5, .6))));
  }
  c += (z - .5) * (i < 2.5 ? .13 : .07);
  c = mix(c, vec3(1.), step(.993, z) * .5 * step(i, 2.5));
  gl_FragColor = vec4(clamp(c, 0., 1.), 1.);
}`;

/** Three petals, two leaves and the stem, each a sheet of small triangles; then six grains of pollen. */
function shape() {
  const points: number[] = [];
  const rows = 34;
  for (let part = 0; part < 6; part++) {
    const columns = part === 5 ? 6 : 16;
    for (let y = 0; y < rows; y++)
      for (let x = 0; x < columns; x++) {
        const [a, b] = [x, x + 1].map((i) => (i / columns) * 2 - 1);
        const [k, j] = [y, y + 1].map((i) => i / rows);
        points.push(a, k, part, b, k, part, a, j, part, b, k, part, b, j, part, a, j, part);
      }
  }
  const triangles = points.length / 3;
  for (let i = 0; i < 6; i++) points.push(i % 3, i > 2 ? 1.05 : 0, 6);
  return { points: new Float32Array(points), triangles };
}

export interface Stand {
  /** Its head. */
  x: number;
  y: number;
  /** Its foot. */
  footX: number;
  footY: number;
  /** How long a petal is. */
  size: number;
  /** Still a bud, that hangs its head. */
  shut?: boolean;
}

/** The page comes first, then the flower. */
const wait = 0.25;

/** The stem grows, the bud rises on it, opens, and turns its face to the hand. */
export function bloom(canvas: HTMLCanvasElement, stand: (w: number, h: number) => Stand) {
  const g = canvas.getContext("webgl", { premultipliedAlpha: true, preserveDrawingBuffer: STILL })!;
  const { at, set, attribute } = program(g, VERTEX, FRAGMENT);
  const { points, triangles } = shape();
  g.bindBuffer(g.ARRAY_BUFFER, g.createBuffer());
  g.bufferData(g.ARRAY_BUFFER, points, g.STATIC_DRAW);
  attribute("a", 3);
  g.enable(g.DEPTH_TEST);
  g.clearColor(0, 0, 0, 0);

  const petals = [0, 1, 2].map(() => new Spring(0, 13, 5.2));
  const sideways = new Spring(0, 14, 5);
  const upways = new Spring(0, 14, 5);
  const sway = new Spring(0, 9, 4.4);
  const facing = new Spring(0, 7, 4.6);

  live(canvas, ({ w, h, density, t, dt, hand, fresh }) => {
    if (fresh) g.viewport(0, 0, canvas.width, canvas.height);
    const { size, footX, footY, shut = false, ...head } = stand(w, h);
    const follow = (spring: Spring, aim: number) => (STILL ? aim : spring.to(aim, dt));
    const near = STILL
      ? 0
      : hand.force * Math.exp(-Math.hypot(hand.x - head.x, hand.y - head.y) / 900);
    const handX = clamp((hand.x - head.x) / 420, -1, 1) * near;
    const handY = clamp((hand.y - head.y) / 420, -1, 1) * near;

    // The end of the stem, and the point that bends it.
    const x =
      head.x +
      (Math.sin(t * 0.62) * 0.045 + Math.sin(t * 0.37 + 1) * 0.03) * size +
      follow(sway, handX * size * 0.14);
    const y = head.y + Math.sin(t * 0.5 + 2) * size * 0.02;
    const bendX = mix(footX, x, -0.12) + size * 0.24 * (head.x < footX ? 1 : -1);
    const bendY = mix(footY, y, 0.72);
    // How far it has grown: the head is there.
    const k = STILL ? 1 : soft((t - wait) / 1.8);
    const on = (a: number, b: number, c: number) =>
      (1 - k) * (1 - k) * a + 2 * (1 - k) * k * b + k * k * c;
    const roll = Math.atan2(
      mix(x - bendX, bendX - footX, 1 - k),
      -mix(y - bendY, bendY - footY, 1 - k),
    );

    const open = petals.map((spring, i) =>
      follow(
        spring,
        !shut && (STILL || t > wait + 1.2 + i * 0.14) ? 1 + Math.sin(t * 0.7 + i * 1.9) * 0.02 : 0,
      ),
    );
    const face = follow(facing, shut ? 0.45 : STILL || t > wait + 1.15 ? 1 : 0);
    const yaw = follow(sideways, -0.2 + Math.sin(t * 0.43) * 0.13 + handX * 0.62) * face;
    const pitch = mix(
      -1.36,
      follow(upways, -0.2 + Math.sin(t * 0.36 + 1) * 0.08 + handY * 0.5),
      face,
    );
    const turn = -roll * (1 - face * 0.86);

    // Up and down, then left and right, then in the plane; column by column.
    const [cy, sy, cp, sp, ct, st] = [yaw, pitch, turn].flatMap((angle) => [
      Math.cos(angle),
      Math.sin(angle),
    ]);
    const columns = [
      [cy, 0, -sy],
      [sy * sp, cp, cy * sp],
      [sy * cp, -sp, cy * cp],
    ];
    g.uniformMatrix3fv(
      at("R"),
      false,
      columns.flatMap(([a, b, c]) => [a * ct - b * st, a * st + b * ct, c]),
    );
    set("r", w, h);
    set("F", footX, footY);
    set("C", bendX, bendY);
    set("E", x, y);
    set("H", on(footX, bendX, x), on(footY, bendY, y));
    set("d", density);
    set("t", t);
    set("grown", Math.max(0.001, k));
    set("op", ...open);
    set("size", size * mix(0.42, 1, STILL ? 1 : ease((t - wait - 0.2) / 2.6)));
    g.clear(g.COLOR_BUFFER_BIT | g.DEPTH_BUFFER_BIT);
    if (k <= 0.002) return;
    g.drawArrays(g.TRIANGLES, 0, triangles);
    g.drawArrays(g.POINTS, triangles, 6);
  });
}
