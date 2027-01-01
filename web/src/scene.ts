// What stands behind the words before the chats: our field by day, as on the site (field/), and by night the lights that come
// together into our flower, as when Intra is first opened. It opens once there is somebody to open for.
import { bloom } from "./field/bloom.ts";
import { air, ease, ground, meadow, type Paper, stage } from "./field/field.ts";
import { lightsFor, type Spot, swarm } from "./field/scenes.ts";

/** The first start's own dusk (ui/kit/bloom_metal.blood). */
const DUSK: [number, string][] = [
  [0, "#ffd3bd"],
  [0.06, "#ffc0ab"],
  [0.13, "#eeb0dc"],
  [0.22, "#a392f0"],
  [0.33, "#5a55dd"],
  [0.46, "#29259a"],
  [0.6, "#0f1048"],
  [0.8, "#04061c"],
];

const dark = matchMedia("(prefers-color-scheme: dark)");

/** Draws behind what is in `gate`. `open` says whether the flower is. */
export function scene(gate: HTMLElement, open: () => boolean) {
  const does = gate.querySelector<HTMLElement>(".does")!;
  const wide = () => gate.clientWidth > 820;
  const canvas = (name: string) => {
    const made = document.createElement("canvas");
    made.className = name;
    made.ariaHidden = "true";
    // A browser may take the graphics away from a page in the background.
    made.addEventListener("webglcontextlost", (e) => e.preventDefault());
    made.addEventListener("webglcontextrestored", draw);
    return made;
  };
  /** Where the ground begins: behind what there is to press. */
  const land = (h: number) =>
    wide() ? h * 0.8 : Math.min(h - 120, does.getBoundingClientRect().top - 44);

  function day() {
    const [sky, lights, tall, near] = ["sky", "lights", "tall", "near"].map(canvas);
    gate.prepend(sky, lights, tall, near);
    const crest = (w: number, h: number) => (x: number) =>
      land(h) + (0.5 - x / w) * 46 - Math.sin((x / w) * 4.2 + 0.6) * 12;
    const head = (w: number, h: number) =>
      wide()
        ? { x: w * 0.72, y: h * 0.4, size: Math.min(190, h * 0.22) }
        : { x: w * 0.68, y: h * 0.25, size: Math.min(w * 0.27, h * 0.15) };
    const foot = (w: number) => (wide() ? w * 0.8 : w * 0.91);
    air(
      sky,
      (g: Paper, w, h) => {
        const far = crest(w, h);
        ground(g, w, h, (x) => far(w - x) - 30, ["#cfcbff", "#a9a5ff", "#8f8bfb"]);
        ground(g, w, h, far, ["#7b78ff", "#5b5cf0", "#4038d6"]);
      },
      (w, h, t) => {
        const { x, y, size } = head(w, h);
        const from = land(h);
        return {
          key: Math.round(from),
          ray: [w * 0.88, from, Math.max(w * 0.7, 300), from - h * 0.08],
          halo: [x, y, size * 1.7, 0.75 * ease((t - 0.6) / 2.4)],
          grow: ease(t / 2.2),
        };
      },
    );
    bloom(tall, (w, h) => ({
      ...head(w, h),
      footX: foot(w),
      footY: crest(w, h)(foot(w)) + 8,
      shut: !open(),
    }));
    swarm(
      lights,
      (w, h) => {
        const { x, y, size } = head(w, h);
        const spot = (
          dx: number,
          dy: number,
          reach: number,
          inks: [string, string, string],
        ): Spot => ({
          x: x + dx * size,
          y: y + dy * size,
          reach: reach * size,
          day: { at: 1.2, from: [x, y], foot: [x + dx * size * 0.9, land(h)], inks },
        });
        return [
          spot(-1.75, 0.5, 0.56, ["#ff9a6b", "#ee8fd6", "#7a6cf5"]),
          spot(-1.05, -1.02, 0.36, ["#ff9a6b", "#8f8cff", "#4a47e8"]),
        ];
      },
      {
        counts: lightsFor([3200, 2100], [1100, 700]),
        loose: 0.08,
        seconds: 2.4,
        ready: (_, t) => open() && t > 1.9,
      },
    );
    const flowers = meadow({ count: 150, seed: 11 });
    stage(near, (g, frame) =>
      flowers(g, frame.w, frame.h, frame, {
        top: crest(frame.w, frame.h),
        fade: frame.h,
        // Words with no button around them stay readable.
        clear: (x, y, size) => {
          if (wide()) return false;
          const over = [...does.querySelectorAll(".quiet:not([hidden])")].map((one) =>
            one.getBoundingClientRect(),
          );
          return over.some((at) => y + size > at.top && y - size < at.bottom + 6);
        },
      }),
    );
  }

  function night() {
    const [sky, lights] = ["sky", "lights"].map(canvas);
    gate.prepend(sky, lights);
    air(sky, (g: Paper, w, h) => {
      const r = Math.hypot(Math.min(w, h / 2), h);
      const light = g.createRadialGradient(
        w * 0.45,
        -r * 0.62,
        r * 0.6,
        w * 0.45,
        -r * 0.62,
        r * 1.62,
      );
      for (const [at, color] of DUSK) light.addColorStop(at, color);
      g.fillStyle = light;
      g.fillRect(0, 0, w, h);
    });
    swarm(
      lights,
      (w, h) => [
        wide()
          ? { x: w * 0.7, y: h * 0.46, reach: Math.min(230, h * 0.3) }
          : { x: w * 0.5, y: h * 0.3, reach: Math.min(w * 0.36, h * 0.19) },
      ],
      { counts: lightsFor([4200], [2400]), seconds: 2.4, ready: (_, t) => open() && t > 0.3 },
    );
  }

  function draw() {
    for (const old of gate.querySelectorAll("canvas")) old.remove();
    try {
      if (dark.matches) night();
      else day();
      gate.dataset.drawn = "";
    } catch (error) {
      // No graphics here: the colours in gate.css stand alone.
      console.warn(error);
      delete gate.dataset.drawn;
      for (const old of gate.querySelectorAll("canvas")) old.remove();
    }
  }
  draw();
  dark.addEventListener("change", draw);
}
