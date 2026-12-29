import * as NodeFS from "node:fs";
import * as NodeURL from "node:url";

const host = NodeFS.readFileSync(
  NodeURL.fileURLToPath(new URL("../ui/host/mac/webs.m", import.meta.url)),
  "utf8",
);
const literal = /static NSString\* const kHeight =\s*@((?:"(?:\\.|[^"\\])*"\s*)+);/;
const script = [...literal.exec(host)[1].matchAll(/"(?:\\.|[^"\\])*"/g)]
  .map((piece) => JSON.parse(piece[0]))
  .join("");

const TOOL = 400;

function run(page, latency) {
  const listeners = {};
  const observers = [];
  const reports = [];
  let view = TOOL;
  let height = 0;
  let tick = 0;
  let resizeAt = null;
  let target = TOOL;
  const root = {
    get scrollHeight() {
      return Math.max(Math.ceil(height), view);
    },
    get clientHeight() {
      return view;
    },
    getBoundingClientRect: () => ({ height }),
  };
  function Observer(fn) {
    return { observe: () => observers.includes(fn) || observers.push(fn) };
  }
  const window = {
    innerWidth: 700,
    get innerHeight() {
      return view;
    },
    ResizeObserver: Observer,
    addEventListener: (type, fn) => (listeners[type] ||= []).push(fn),
    webkit: {
      messageHandlers: {
        intraHeight: {
          postMessage: (value) => {
            reports.push(value);
            target = value === 0 ? TOOL : Math.min(20000, Math.max(80, value));
            if (target !== view && resizeAt === null) resizeAt = tick + latency;
          },
        },
      },
    },
  };
  height = page(view, tick, height);
  new Function("window", "document", "ResizeObserver", script)(
    window,
    { documentElement: root, body: {} },
    Observer,
  );
  for (tick = 1; tick <= 4000; tick++) {
    height = page(view, tick, height);
    if (resizeAt === tick) {
      resizeAt = null;
      view = target;
      height = page(view, tick, height);
      for (const fn of listeners.resize || []) fn({ type: "resize" });
    }
    for (const fn of observers) fn([]);
  }
  return { frame: view, reports };
}

const steps = (every, heights) => (_, tick) =>
  heights[Math.min(heights.length - 1, Math.floor(tick / every))];
const animate = (keys, per) => (_, tick) => keys[Math.min(keys.length - 1, Math.floor(tick / per))];

let failures = 0;
const check = (label, page, frame) => {
  for (const latency of [1, 2, 3, 7]) {
    const got = run(page, latency);
    const ok = got.frame === frame && got.reports.length <= 301;
    if (ok) continue;
    failures++;
    console.log(
      `FAIL - ${label} (frame lag ${latency}): frame ${got.frame}, want ${frame}; reports ${got.reports.slice(0, 8)} (${got.reports.length})`,
    );
  }
  console.log(`ran - ${label}`);
};

check("100vh + 18 follows its frame and keeps the tool's height", (v) => v + 18, TOOL);
check("110vh follows its frame", (v) => v * 1.1 + 16, TOOL);
check("calc(100vh + 5%) follows its frame", (v) => v * 1.05 + 16, TOOL);
check("100vh - 10 shrinks after its frame", (v) => v - 10, TOOL);
for (const every of [1, 2, 3, 7, 40])
  check(
    `a page that loads in 4 steps, one every ${every}`,
    steps(every, [420, 600, 800, 1000]),
    1000,
  );
for (const per of [1, 2, 9]) {
  check(
    `a section opening, a step every ${per}`,
    animate([420, 440, 480, 540, 590, 600], per),
    600,
  );
  check(
    `a section opening then closing, a step every ${per}`,
    animate([420, 440, 480, 540, 590, 600, 590, 540, 480, 440, 420], per),
    420,
  );
}
for (const every of [1, 2, 3, 7])
  check(
    `equal steps landing with the frame, one every ${every}`,
    steps(every, [420, 620, 820, 1020, 1220]),
    1220,
  );
check("a linear opening, 20 a frame", animate([420, 440, 460, 480, 500, 520, 540], 1), 540);
check("one late image", steps(120, [300, 900]), 900);
check(
  "100vh under a height transition cannot grow without end",
  (v, _, h) => (h ? Math.min(v + 18, h + 3) : v + 18),
  TOOL,
);

console.log(failures ? `html-height: ${failures} failure(s)` : "html-height: ok");
process.exit(failures ? 1 : 0);
