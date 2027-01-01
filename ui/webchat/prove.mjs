// prove.mjs <built folder> <pictures folder>: opens the built web screen in headless Chromium and holds it to what a
// person does: it draws, a press on another thread changes it, typed words show in the composer, the chat scrolls. Once with
// WebGPU on a processor's Vulkan and once with Canvas 2D, side by side. Says the sizes and times it measured. Needs Playwright's Chromium.
import { createServer } from "node:http";
import { readFile, mkdir } from "node:fs/promises";
import { createRequire } from "node:module";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { extname, join, resolve } from "node:path";
import assert from "node:assert/strict";

const { chromium } = createRequire(import.meta.url)("playwright");
const [folder, pictures] = process.argv.slice(2).map((p) => resolve(p));
await mkdir(pictures, { recursive: true });
const types = {
  ".html": "text/html",
  ".css": "text/css",
  ".js": "text/javascript",
  ".json": "application/json",
  ".wasm": "application/wasm",
  ".ttf": "font/ttf",
};
// The screen's `main.js` and its made-up hub are the prover's own.
const own = fileURLToPath(new URL(".", import.meta.url)),
  repo = join(own, "../..");
execFileSync("python3", [
  "-I",
  join(repo, "scripts/lib/web-screen-hub.py"),
  repo,
  join(pictures, "hub.json"),
]);
const mine = { "/main.js": join(own, "prove-hub.js"), "/hub.json": join(pictures, "hub.json") };
const server = createServer(async (req, res) => {
  const path = new URL(req.url, "http://x").pathname;
  try {
    // The wasm goes out as a server would send it.
    const packed = path === "/surface.wasm";
    const body = await readFile(
      mine[path] ?? join(folder, path === "/" ? "index.html" : packed ? `${path}.br` : path),
    );
    res
      .writeHead(200, {
        "content-type": types[extname(path)] ?? "text/html",
        ...(packed && { "content-encoding": "br" }),
      })
      .end(body);
  } catch {
    res.writeHead(404).end();
  }
});
await new Promise((done) => server.listen(0, "127.0.0.1", done));

const sizeOf = async (name) => (await readFile(join(folder, name))).length;
console.log({
  wasmBytes: await sizeOf("surface.wasm"),
  brotliBytes: await sizeOf("surface.wasm.br"),
});

// WebGPU's canvas is shown through ANGLE, so both must be on the one Vulkan: with ANGLE on another, Chromium has no memory the
// two can share ("Could not find SharedImageBackingFactory") and drops the device at the canvas's first texture.
// A processor takes seconds for a WebGPU frame of a full window: there the window is small, with nothing moving, and what is typed short.
const PAINTERS = {
  WebGPU: {
    args: [
      "--enable-unsafe-webgpu",
      "--use-webgpu-adapter=swiftshader",
      "--use-angle=swiftshader",
      "--enable-features=Vulkan",
      "--use-vulkan=swiftshader",
    ],
    windows: { desktop: [{ width: 900, height: 560 }, 1] },
    reducedMotion: "reduce",
    typed: "Hey",
    turns: 10,
  },
  "Canvas 2D": {
    args: ["--disable-gpu", "--disable-features=WebGPU"],
    windows: { desktop: [{ width: 1280, height: 800 }, 2] },
    typed: "Also add a test for it",
    turns: 60,
  },
};
const median = (list) => [...list].sort((a, b) => a - b)[Math.floor(list.length / 2)];
async function prove(painter) {
  const { args, windows, reducedMotion, typed: line, turns } = PAINTERS[painter];
  const browser = await chromium.launch({ args });
  try {
    for (const [kind, [viewport, dpr]] of Object.entries(windows)) {
      const name = `${painter === "WebGPU" ? "gpu" : "2d"}-${kind}`;
      const page = await browser.newPage({
        viewport,
        deviceScaleFactor: dpr,
        colorScheme: "dark",
        reducedMotion,
      });
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      page.on("console", (m) => {
        if (m.type() === "error" || m.type() === "warning") errors.push(m.text());
      });
      // The runs of words in the frame the page shows, which is what a person can read on it.
      await page.addInitScript(() => {
        const instantiate = WebAssembly.instantiateStreaming;
        WebAssembly.instantiateStreaming = async (...given) => {
          const made = await instantiate.call(WebAssembly, ...given),
            wasm = made.instance.exports;
          const handles = [],
            take = (read, bytes, room) => {
              const at = wasm.blood_alloc(bytes, 16) >>> 0;
              return {
                at,
                n: read(handles[0], at, room) >>> 0,
                free: () => wasm.blood_free(at, bytes),
              };
            };
          const open = wasm.open_surface;
          made.instance = {
            exports: {
              ...wasm,
              open_surface: (...a) => {
                handles.push(open(...a));
                return handles[0];
              },
            },
          };
          window.painted = async () => {
            const { readRuns } = await import("./text.js"),
              { STRIDE } = await import("./abi.js");
            const text = take(wasm.read_surface_text, 1 << 20, 1 << 20),
              runs = take(wasm.read_surface_runs, 4096 * STRIDE.run, 4096);
            try {
              return readRuns(wasm.memory.buffer, runs.at, runs.n, text.at, text.n).map(
                ({ text, x, y, h }) => ({ text, x, y: y + h / 2 }),
              );
            } finally {
              text.free();
              runs.free();
            }
          };
          return made;
        };
        // The frames the GPU has yet to finish.
        window.owed = 0;
        if (!globalThis.GPUQueue) return;
        const { submit } = GPUQueue.prototype;
        GPUQueue.prototype.submit = function (work) {
          submit.call(this, work);
          window.owed++;
          this.onSubmittedWorkDone().then(() => window.owed--);
        };
      });
      const url = `http://127.0.0.1:${server.address().port}/`;
      await page.goto(url);
      await page.waitForFunction(
        () => document.documentElement.dataset.ready || !document.getElementById("error").hidden,
        null,
        { timeout: 60000 },
      );
      assert.equal(await page.locator("#error").textContent(), "", "the page failed");
      const firstFrameMs = Math.round(await page.evaluate(() => performance.now()));
      const settle = async () => {
        await page.waitForTimeout(700);
        await page.waitForFunction(() => window.owed === 0, null, { timeout: 60000 });
      };
      const words = () =>
        page.evaluate(async () => (await window.painted()).map((p) => p.text).join(" "));
      const shot = async (step) => {
        await page.screenshot({ path: join(pictures, `${name}-${step}.png`) });
      };
      assert.equal(
        await page.evaluate(() =>
          document.getElementById("back").getContext("webgpu") ? "WebGPU" : "Canvas 2D",
        ),
        painter,
      );
      const controls = () => page.$$eval("#access button", (all) => all.map((b) => b.ariaLabel));
      await settle();
      const press = async (label) => {
        const at = await page
          .locator(`#access button[aria-label="${label}"]`)
          .first()
          .boundingBox();
        await page.mouse.click(at.x + at.width / 2, at.y + at.height / 2);
        await settle();
      };
      console.log(name, { painter, firstFrameMs, controls: (await controls()).slice(0, 40) });
      await shot("1-open");

      if ((await controls()).includes("Find auth vulnerabilities"))
        await press("Find auth vulnerabilities");
      await shot("2-first-thread");
      const before = await words();
      console.log(name, "first thread:", before.slice(0, 600));

      await press("Rate limit the login route");
      const after = await words();
      await shot("3-other-thread");
      assert.notEqual(after, before, "a press on another thread changed nothing");
      assert.match(after.replace(/\s/g, ""), /notforgetit/, "the other thread is not shown");

      // The chat opens at its end: up is where there is more.
      // Right of the sidebar.
      const at = { x: viewport.width * 0.65, y: viewport.height * 0.4 };
      await page.mouse.move(at.x, at.y);
      await page.mouse.wheel(0, -500);
      await settle();
      const scrolled = await words();
      await shot("4-scrolled");
      assert.notEqual(scrolled, after, "the wheel did not scroll");

      const box = await page.evaluate(
        async () =>
          (await window.painted()).find((p) =>
            /^(Ask|Message|Reply|Plan|Describe|Follow|Send|Type)/i.test(p.text),
          ) ?? null,
      );
      console.log(name, "composer placeholder:", box);
      if (box) {
        await page.mouse.click(box.x + 4, box.y);
        await settle();
        await page.keyboard.type(line, { delay: 20 });
        await page.keyboard.press("Backspace");
        await page.keyboard.type("!");
        await settle();
      }
      await shot("5-typed");
      const typed = (await words())
        .replace(/\s/g, "")
        .includes(`${line.slice(0, -1)}!`.replace(/\s/g, ""));
      console.log(name, "composer shows the words:", typed);
      assert.ok(typed, "the typed words do not show");

      // A frame is what one event costs: the wasm's step and the painting, on this thread.
      const frameMs = await page.evaluate(async (turns) => {
        const surface = document.getElementById("surface"),
          box = surface.getBoundingClientRect();
        const times = [];
        for (let i = 0; i < turns; i++) {
          const init = {
            bubbles: true,
            cancelable: true,
            clientX: box.width * 0.85,
            clientY: box.height * 0.4,
            deltaY: i % 20 < 10 ? -40 : 40,
          };
          const from = performance.now();
          surface.dispatchEvent(new WheelEvent("wheel", init));
          times.push(performance.now() - from);
          await new Promise(requestAnimationFrame);
        }
        return times;
      }, turns);
      await settle();
      console.log(name, {
        scrollFrameMsMedian: +median(frameMs).toFixed(1),
        worst: +Math.max(...frameMs).toFixed(1),
      });
      assert.deepEqual(
        errors.filter((e) => !e.startsWith("Using Canvas 2D") && e !== "No available adapters."),
        [],
        "the page complained",
      );
      if (errors.length) console.log(name, errors);
      await page.close();
    }
  } finally {
    await browser.close();
  }
}
try {
  await Promise.all(Object.keys(PAINTERS).map(prove));
} finally {
  server.close();
}
