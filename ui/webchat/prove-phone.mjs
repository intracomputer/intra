// prove-phone.mjs <built folder> <pictures folder>: opens the built web screen as a phone in headless Chromium and uses it with a finger
// (touch events through the DevTools protocol): opens a thread, scrolls, coasts, types, holds a row, picks words, goes back by button, edge
// and browser. Says how long a frame of a scroll takes. Needs Playwright's Chromium.
import { createServer } from "node:http";
import { readFile, writeFile, mkdir } from "node:fs/promises";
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
  ".png": "image/png",
  ".webmanifest": "application/manifest+json",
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
const mine = {
  "/main.js": join(own, "prove-hub.js"),
  "/hub.json": join(pictures, "hub.json"),
};
const server = createServer(async (req, res) => {
  const path = new URL(req.url, "http://x").pathname;
  try {
    const body = await readFile(mine[path] ?? join(folder, path === "/" ? "index.html" : path));
    res.writeHead(200, { "content-type": types[extname(path)] ?? "text/html" }).end(body);
  } catch {
    res.writeHead(404).end();
  }
});
await new Promise((done) => server.listen(0, "127.0.0.1", done));
const url = `http://127.0.0.1:${server.address().port}/`;
const LONG = "Rate limit the login route";
const FIRST = "Find auth vulnerabilities";

async function phone(browser, name, { width, height, scheme }, use) {
  const context = await browser.newContext({
    viewport: { width, height },
    deviceScaleFactor: 3,
    isMobile: true,
    hasTouch: true,
    colorScheme: scheme,
    permissions: ["clipboard-read", "clipboard-write"],
  });
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => {
    if (m.type() === "error") errors.push(m.text());
  });
  // The runs of words in the frame the page shows, which is what a person can read on it (as in prove.mjs).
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
  });
  await page.goto(url);
  await page.waitForFunction(() => document.documentElement.dataset.ready === "1");
  const cdp = await context.newCDPSession(page);
  await cdp.send("Emulation.setTouchEmulationEnabled", {
    enabled: true,
    maxTouchPoints: 5,
  });
  const touch = (type, x, y) =>
    cdp.send("Input.dispatchTouchEvent", {
      type,
      touchPoints: type === "touchEnd" ? [] : [{ x, y }],
    });
  const wait = (ms) => page.waitForTimeout(ms);
  const p = {
    page,
    width,
    height,
    wait,
    shot: (at) => page.screenshot({ path: join(pictures, `${name}-${at}.png`) }),
    words: () => page.evaluate(async () => (await window.painted()).map((p) => p.text).join(" ")),
    controls: () =>
      page.evaluate(() =>
        [...document.querySelectorAll("#access button, #access-overlay button")].map((b) => {
          const r = b.getBoundingClientRect();
          return {
            name: b.ariaLabel ?? "",
            over: !!b.closest("#access-overlay"),
            x: r.x,
            y: r.y,
            w: r.width,
            h: r.height,
          };
        }),
      ),
    async tap(x, y) {
      await touch("touchStart", x, y);
      await wait(40);
      await touch("touchEnd");
      await wait(450);
    },
    async hold(x, y) {
      await touch("touchStart", x, y);
      await wait(600);
      await touch("touchEnd");
      await wait(300);
    },
    // From one place to another in `ms`; `rests`: the finger stands still before it lets go, so nothing coasts.
    async swipe(x, y, tx, ty, ms, rests = false) {
      await touch("touchStart", x, y);
      const steps = Math.max(Math.round(ms / 16), 2);
      for (let i = 1; i <= steps; i++) {
        await touch("touchMove", x + ((tx - x) * i) / steps, y + ((ty - y) * i) / steps);
        await wait(12);
      }
      if (rests) await wait(160);
      await touch("touchEnd");
    },
    async press(label) {
      const all = await p.controls(),
        one = all.findLast((c) => c.name === label);
      assert.ok(one, `no control is called "${label}": ${all.map((c) => c.name).join(", ")}`);
      await p.tap(one.x + one.w / 2, one.y + one.h / 2);
    },
    // Every word and how high it stands: another place is another answer, though the same words are in view.
    heights: () =>
      page.evaluate(async () => (await window.painted()).map((p) => `${p.text}@${p.y}`).join("|")),
    // Where a painted word stands.
    at: (word) =>
      page.evaluate(
        async (w) =>
          // Under the header, where a finger reaches it.
          (await window.painted()).find((p) => p.text.includes(w) && p.y > 90) ?? null,
        word,
      ),
    written: () =>
      page.evaluate(() => {
        const a = document.getElementById("written");
        return { focused: document.activeElement === a, value: a.value };
      }),
  };
  try {
    await use(p);
  } finally {
    if (process.exitCode || errors.length) console.log(name, errors);
    await context.close();
  }
  assert.deepEqual(errors, [], "the page complained");
}

const browser = await chromium.launch({
  args: ["--disable-gpu", "--disable-features=WebGPU"],
});
try {
  // Every shader of the app, as this browser's own compiler takes it: one that fails would only be missing from its screen.
  await phone(browser, "shaders", { width: 390, height: 844, scheme: "dark" }, async (p) => {
    const said = await p.page.evaluate(async () => {
      const gl = document.createElement("canvas").getContext("webgl2");
      return Object.values((await import("./shades.js")).default).map(({ name, code }) => {
        const made = gl.createShader(gl.FRAGMENT_SHADER);
        gl.shaderSource(made, code);
        gl.compileShader(made);
        return gl.getShaderParameter(made, gl.COMPILE_STATUS)
          ? ""
          : `${name}: ${gl.getShaderInfoLog(made)}`;
      });
    });
    assert.deepEqual(said.filter(Boolean), [], "a shader of the app is not one for a page");
  });
  for (const scheme of process.env.ONLY_TYPING || process.env.ONLY_TASKS ? [] : ["dark", "light"])
    await phone(browser, scheme, { width: 390, height: 844, scheme }, async (p) => {
      await p.shot("1-threads");
      const small = (await p.controls()).filter((c) => c.w > 0 && c.h > 0 && c.h < 44);
      assert.deepEqual(small, [], "something to press is lower than a finger needs");

      await p.press(LONG);
      await p.shot("2-chat");
      assert.match(await p.words(), /Step 8/, "the chat did not open");
      assert.equal(
        (await p.written()).focused,
        false,
        "the keyboard came though nobody asked for it",
      );
      assert.deepEqual(
        (await p.controls()).filter((c) => c.w > 0 && c.h > 0 && c.h < 44),
        [],
        "something to press in the chat is lower than a finger needs",
      );

      // One to one, but for the first step, which tells a scroll from a tap.
      const from = await p.at("Step 7");
      await p.swipe(200, 300, 200, 420, 200, true);
      const to = await p.at("Step 7");
      assert.ok(
        Math.abs(to.y - from.y - 120) <= 10,
        `120 points of a finger moved the words by ${to.y - from.y}`,
      );
      // It coasts after it let go.
      await p.swipe(200, 300, 200, 500, 100);
      await p.wait(30);
      const early = await p.heights();
      await p.wait(700);
      assert.notEqual(await p.heights(), early, "nothing coasted");
      await p.shot("3-scrolled");
      await p.wait(1500);
      await p.press("Jump to latest");

      // The keyboard comes for the box, and what is typed shows.
      const box = await p.at("Ask anything");
      await p.tap(box.x + 20, box.y);
      assert.equal((await p.written()).focused, true, "a tap on the box brought no keyboard");
      await p.page.keyboard.type("Also add a test fro it", { delay: 5 });
      // A correction, as a phone's keyboard makes it: a word in the middle becomes another.
      await p.page.evaluate(() => {
        const a = document.getElementById("written");
        a.setRangeText("for", a.value.indexOf("fro"), a.value.indexOf("fro") + 3, "end");
        a.dispatchEvent(new InputEvent("input", { inputType: "insertReplacementText" }));
      });
      await p.wait(200);
      assert.match(await p.words(), /Also add a test for it/, "the corrected words do not show");
      // An input method: its letters show while it composes.
      const cdp = await p.page.context().newCDPSession(p.page);
      await p.page.evaluate(() => {
        const a = document.getElementById("written");
        a.setSelectionRange(a.value.length, a.value.length);
        window.ended = 0;
        a.addEventListener("compositionend", () => window.ended++);
        const set = a.setSelectionRange;
        a.setSelectionRange = function (...at) {
          window.ended++;
          set.apply(this, at);
        };
      });
      await cdp.send("Input.imeSetComposition", {
        text: " に",
        selectionStart: 2,
        selectionEnd: 2,
      });
      await cdp.send("Input.imeSetComposition", {
        text: " にほ",
        selectionStart: 3,
        selectionEnd: 3,
      });
      // The word is the keyboard's until it is done with it: to touch the field before then ends it half way.
      assert.equal(
        await p.page.evaluate(() => window.ended),
        0,
        "the word was ended while it was written",
      );
      await cdp.send("Input.insertText", { text: " 日本" });
      await p.wait(200);
      assert.match(
        (await p.words()).replace(/\s/g, ""),
        /testforit日本/,
        "what an input method wrote does not show",
      );
      assert.equal((await p.written()).value, "Also add a test for it 日本");
      await p.shot("4-typed");

      // The keyboard takes the lower half: the box stands over it.
      const full = p.height;
      await p.page.evaluate(() => {
        const v = window.visualViewport;
        Object.defineProperty(v, "height", {
          get: () => innerHeight - 336,
          configurable: true,
        });
        v.dispatchEvent(new Event("resize"));
      });
      await p.wait(300);
      const send = (await p.controls()).find((c) => c.name === "Send");
      assert.ok(send && send.y + send.h <= full - 336, "the box is under the keyboard");
      await p.shot("5-keyboard");
      await p.page.evaluate(() => {
        delete window.visualViewport.height;
        window.visualViewport.dispatchEvent(new Event("resize"));
      });
      await p.wait(300);

      // One menu, and the right panel as a screen.
      await p.press(`Thread actions: ${LONG}`);
      assert.ok(
        (await p.controls()).some((c) => c.name === "Changes"),
        "the menu did not open",
      );
      await p.shot("6-menu");
      // The browser's Back shuts what floats first, then goes to the list.
      await p.page.goBack();
      await p.wait(400);
      assert.ok(!(await p.controls()).some((c) => c.name === "Changes"), "Back left the menu open");
      assert.match(await p.words(), /Step/, "Back took the chat with the menu");
      await p.press(`Thread actions: ${LONG}`);
      await p.press("Changes");
      await p.shot("7-panel");
      await p.press("Back");
      assert.match(await p.words(), /Step/, "the panel did not give the chat back");

      // Held, words are picked, and their menu copies them.
      await p.swipe(200, 300, 200, 500, 200, true);
      const word = await p.at("attempts");
      await p.hold(word.x + 20, word.y);
      await p.shot("8-picked");
      await p.press("Copy");
      const copied = await p.page.evaluate(() => navigator.clipboard.readText());
      assert.ok(copied.length > 0, "nothing was copied");

      // From the left edge back, half way in the hand.
      const cdp2 = await p.page.context().newCDPSession(p.page);
      const finger = (type, x) =>
        cdp2.send("Input.dispatchTouchEvent", {
          type,
          touchPoints: type === "touchEnd" ? [] : [{ x, y: 400 }],
        });
      await finger("touchStart", 5);
      for (let x = 20; x <= 240; x += 20) {
        await finger("touchMove", x);
        await p.wait(16);
      }
      await p.shot("9-half-back");
      await finger("touchEnd");
      await p.wait(500);
      assert.ok(
        (await p.controls()).some((c) => c.name === FIRST),
        "the edge did not go back",
      );
      assert.doesNotMatch(await p.words(), /Step/, "the chat still shows");

      // The browser's Back shuts the box of a new thread too, and never leaves the app with it open.
      await p.press("New thread");
      await p.page.goBack();
      await p.wait(400);
      assert.ok(
        (await p.controls()).some((c) => c.name === FIRST),
        "Back left the app",
      );

      // Held, a row opens its menu, and is not opened itself.
      const row = (await p.controls()).find((c) => c.name === FIRST);
      await p.hold(row.x + row.w / 2, row.y + row.h / 2);
      assert.ok(
        (await p.controls()).some((c) => c.name === "Pin"),
        "a row that was held has no menu",
      );
      await p.shot("10-row-menu");
      await p.page.goBack();
      await p.wait(300);
      await p.press(FIRST);
      assert.match(await p.words(), /Two fixes/);
      await p.shot("11-other-chat");
      await p.page.goBack();
      await p.wait(400);
      assert.doesNotMatch(
        await p.words(),
        /Two fixes/,
        "the browser's Back did not go to the list",
      );
      assert.equal(
        await p.page.evaluate(() => scrollY + scrollX + (visualViewport.scale - 1)),
        0,
        "the page itself moved",
      );

      // The model's picker, whose rows a finger presses too.
      await p.press(FIRST);
      const chip = (await p.controls()).find((c) => c.name === "Opus");
      await p.tap(chip.x + chip.w / 2, chip.y + chip.h / 2);
      await p.shot("12-models");
      const low = (await p.controls()).filter(
        (c) => c.over && c.name && c.w > 0 && c.h > 0 && c.h < 44,
      );
      assert.deepEqual(low, [], "something in the picker is lower than a finger needs");
      await p.page.goBack();
      await p.wait(300);
      await p.page.goBack();
      await p.wait(400);

      if (scheme !== "dark") return;
      // A step of the finger: the wasm's work and the painting, on this thread.
      await p.press(LONG);
      const times = await p.page.evaluate(async () => {
        const surface = document.getElementById("surface"),
          out = [];
        const say = (type, y) =>
          surface.dispatchEvent(
            new PointerEvent(type, {
              bubbles: true,
              cancelable: true,
              pointerId: 9,
              pointerType: "touch",
              isPrimary: true,
              clientX: 200,
              clientY: y,
            }),
          );
        say("pointerdown", 300);
        for (let i = 0; i < 90; i++) {
          const from = performance.now();
          say("pointermove", 300 + (i % 60 < 30 ? i % 30 : 30 - (i % 30)) * 9);
          out.push(performance.now() - from);
          await new Promise(requestAnimationFrame);
        }
        say("pointerup", 300);
        return out.sort((a, b) => a - b);
      });
      console.log({
        dragFrameMs: {
          median: +times[45].toFixed(1),
          p95: +times[85].toFixed(1),
          worst: +times[89].toFixed(1),
        },
        picked: copied,
      });
    });
  // Leads and their tasks, over the hub of their own story.
  const story = JSON.parse(
    await readFile(join(repo, "plugins/code/house/stories/phone-leads.json"), "utf8"),
  );
  // The hub says with a thread what it waits for.
  for (const { answer } of story.given.hub["threads.follow"].cases)
    for (const { data } of answer.events)
      data.thread.asks = data.rows.filter((r) => r.kind === "request" && r.status === "waiting");
  // And what a project's folder holds, or a note says that it can't be read.
  const { "files.list": files, "git.head": head } = JSON.parse(
    await readFile(join(repo, "plugins/code/house/stories/97-chat-done.json"), "utf8"),
  ).given.hub;
  const did = { error: { code: "unavailable", message: "" } };
  Object.assign(story.given.hub, {
    "files.list": files,
    "git.head": head,
    "tasks.add": did,
    "tasks.start": did,
    "tasks.lead": did,
  });
  mine["/hub.json"] = join(pictures, "hub-tasks.json");
  await writeFile(
    mine["/hub.json"],
    JSON.stringify({ ...story.given.hub, clock: "1970-01-01T00:00:00Z" }),
  );
  for (const scheme of process.env.ONLY_TYPING ? [] : ["dark", "light"])
    await phone(browser, `tasks-${scheme}`, { width: 390, height: 844, scheme }, async (p) => {
      const back = async () => {
        await p.page.goBack();
        await p.wait(450);
      };
      // What stands in something large enough is pressed with it.
      const low = async (where) => {
        const all = (await p.controls()).filter((c) => c.w > 0 && c.h > 0),
          large = all.filter((c) => c.h >= 44),
          within = (c) =>
            large.some(
              (l) => l.x <= c.x && l.y <= c.y && l.x + l.w >= c.x + c.w && l.y + l.h >= c.y + c.h,
            );
        assert.deepEqual(
          all.filter((c) => c.h < 44 && !within(c)),
          [],
          `${where}: something to press is lower than a finger needs`,
        );
      };
      const asked = (route) =>
        p.page.evaluate(
          (r) => window.asked.filter((a) => a.route === r).map((a) => a.input),
          route,
        );
      await p.wait(1500);
      await p.shot("1-leads");
      await low("the list");

      await p.press("Tasks");
      await p.shot("2-tasks");
      await low("the tasks");
      const from = await p.at("Phone app");
      await p.swipe(200, 600, 200, 480, 200, true);
      const to = await p.at("Phone app");
      assert.ok(Math.abs(from.y - to.y - 120) <= 10, `the tasks scrolled by ${from.y - to.y}`);
      await p.swipe(200, 480, 200, 700, 200, true);

      // One that asks is answered here, and Back goes to the list of them, not out of it.
      await p.press("Sign-in is slow, Needs you");
      await p.shot("3-asks");
      const way = await p.at("Keep for a week");
      await p.tap(way.x + 20, way.y);
      await p.swipe(200, 600, 200, 300, 200, true);
      await p.shot("4-chosen");
      await back();
      assert.match(await p.words(), /Write the notes/, "Back did not go to the tasks");

      // A new one, with the keyboard up.
      await p.press("New task");
      assert.equal((await p.written()).focused, true, "a new task brought no keyboard");
      const cdp = await p.page.context().newCDPSession(p.page);
      await p.page.keyboard.type("Export as ", { delay: 5 });
      await cdp.send("Input.imeSetComposition", {
        text: "ação",
        selectionStart: 4,
        selectionEnd: 4,
      });
      await cdp.send("Input.insertText", { text: "ação" });
      await p.page.evaluate(() => {
        const v = window.visualViewport;
        Object.defineProperty(v, "height", { get: () => innerHeight - 336, configurable: true });
        v.dispatchEvent(new Event("resize"));
      });
      await p.wait(300);
      await p.shot("5-new");
      assert.match(await p.words(), /Export as ação/, "what was typed does not show");
      await low("a new task");
      const add = (await p.controls()).find((c) => c.name === "Add task");
      assert.ok(add.y + add.h <= p.height - 336, "the new task is under the keyboard");
      await p.press("Add task");
      assert.deepEqual(
        (await asked("tasks.add")).map((a) => a.title),
        ["Export as ação"],
        "the task was not asked for as it was typed",
      );
      await p.page.evaluate(() => {
        delete window.visualViewport.height;
        window.visualViewport.dispatchEvent(new Event("resize"));
      });
      await p.wait(300);
      await p.shot("6-added");
      while (/New task/.test(await p.words()) || !/New thread/.test(await p.words())) await back();
      assert.match(await p.words(), /Compare tide data/, "Back did not leave the tasks");

      // Start one.
      await p.press("Tasks");
      await p.press("Phone app, To do");
      await p.shot("7-to-do");
      await low("a task to do");
      // A person who has seen its page for a moment can start it; a second tap that came with the first can't (404-tasks-review.json).
      await p.wait(700);
      await p.press("Start");
      assert.equal((await asked("tasks.start")).length, 1, "the task was not started");
      while (!/New thread/.test(await p.words())) await back();

      // Its threads come out under it, and go back.
      await p.press("Show 3 sub-threads");
      assert.match(await p.words(), /Icons in dark/, "the lead's threads did not come out");
      await p.shot("7-under-a-lead");
      await p.press("Hide 3 sub-threads");

      // A lead: its chat with its tasks over the box, its menu, and its tasks as a screen of their own.
      await p.press("Intra");
      await p.shot("8-lead");
      await low("a lead's chat");
      await p.press("Thread actions: Intra");
      await p.shot("9-menu");
      await low("a lead's menu");
      await p.press("Look");
      await p.wait(600);
      await p.shot("9-look");
      await p.press("Tulip");
      assert.deepEqual(
        (await asked("tasks.lead")).map((a) => a.figure?.split(".")[1]),
        ["4"],
        "the look that was pressed is not the one asked for",
      );
      await back();
      await p.press("Tasks");
      await p.shot("10-its-tasks");
      await low("a lead's tasks");
      await p.press("Phone app, To do");
      await p.shot("11-its-task");
      await back();
      assert.match(await p.words(), /Let people export a chat/, "Back did not go to its tasks");
      await back();
      assert.match(await p.words(), /Ask anything/, "Back did not go to its chat");
      await back();
      assert.match(await p.words(), /New thread/, "Back did not go to the list");

      await p.press("Tasks");
      await p.press("Set up leads");
      await p.shot("12-set-up");
      await low("the leads set up at once");
    });
  if (process.env.ONLY_TASKS) process.exit(0);
  mine["/hub.json"] = join(pictures, "hub.json");
  // The keyboard owns the field: while a person writes, in any script and by any way a keyboard has, the app reads it and never
  // touches it. To touch it is what made a phone's keyboard start over, so that letters came twice or changed.
  const SCRIPTS = {
    Portuguese: "Não é só a correção da página, são ações também",
    Russian: "Исправь страницу входа и запусти все проверки",
    Greek: "Διόρθωσε τη σελίδα σύνδεσης και τρέξε τα τεστ",
    Japanese: "ログインページを直してからテストを全部実行してください",
    Chinese: "请修复登录页面然后运行所有的测试并告诉我结果如何",
    Korean: "로그인 페이지를 고치고 모든 테스트를 실행해 주세요",
    Arabic: "أصلح صفحة تسجيل الدخول ثم شغل كل الاختبارات",
    Hebrew: "תקן את דף הכניסה ואז הרץ את כל הבדיקות בבקשה",
    Hindi: "लॉगिन पेज ठीक करो और फिर सारे टेस्ट चलाओ",
    Thai: "แก้หน้าเข้าสู่ระบบแล้วรันการทดสอบทั้งหมด",
    Vietnamese: "Sửa trang đăng nhập rồi chạy tất cả bài kiểm tra",
    emoji: "👩‍💻 fixed 🇧🇷 the 👍🏽 login ❤️‍🔥 page 1️⃣ and all of it 🏳️‍🌈",
  };
  await phone(browser, "typing", { width: 390, height: 844, scheme: "light" }, async (p) => {
    await p.press(FIRST);
    const box = await p.at("Ask anything");
    await p.tap(box.x + 20, box.y);
    const cdp = await p.page.context().newCDPSession(p.page);
    await p.page.evaluate(() => {
      const a = document.getElementById("written"),
        value = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value"),
        select = a.setSelectionRange;
      window.touched = [];
      Object.defineProperty(a, "value", {
        configurable: true,
        get: () => value.get.call(a),
        set(to) {
          window.touched.push(`value ${to}`);
          value.set.call(a, to);
        },
      });
      a.setSelectionRange = (...at) => {
        window.touched.push(`selection ${at}`);
        select.apply(a, at);
      };
    });
    const touched = () => p.page.evaluate(() => window.touched.splice(0));
    // \u200f only says that a line reads from the right.
    const bare = (text) => text.replace(/[\s\u200f]/g, "");
    const clear = async () => {
      await p.page.keyboard.press("ControlOrMeta+a");
      await p.page.keyboard.press("Backspace");
      await p.wait(60);
      assert.equal((await p.written()).value, "");
    };
    const compose = async (word) => {
      const letters = [...word];
      for (let n = 1; n <= letters.length; n++) {
        const text = letters.slice(0, n).join("");
        await cdp.send("Input.imeSetComposition", {
          text,
          selectionStart: text.length,
          selectionEnd: text.length,
        });
      }
      await cdp.send("Input.insertText", { text: word });
    };
    for (const [script, text] of Object.entries(SCRIPTS)) {
      // Letter by letter, then with every word composed, each over more than one line and with a Return in it.
      for (const composed of [false, true]) {
        const way = `${script}, ${composed ? "composed" : "by letter"}`;
        for (const [i, part] of [text, text].entries()) {
          if (i) await p.page.keyboard.press("Enter");
          if (composed) for (const word of part.split(/(?<= )/)) await compose(word);
          else for (const letter of part) await cdp.send("Input.insertText", { text: letter });
        }
        await p.wait(80);
        assert.equal(
          (await p.written()).value,
          `${text}\n${text}`,
          `${way}: other words are in the field`,
        );
        assert.deepEqual(
          await touched(),
          [],
          `${way}: the field was touched while it was written in`,
        );
        await p.shot(script);
        const shows = bare(await p.words());
        assert.ok(
          shows.includes(bare(text + text)),
          `${way}: what shows is not what was typed: ${shows}`,
        );
        await clear();
        await touched();
      }
    }
    // A Return and a word in the middle of a line, and an erase over the break.
    await p.page.keyboard.type("Fix the page and run it");
    for (let i = 0; i < 11; i++) await p.page.keyboard.press("ArrowLeft");
    // An arrow is the app's own key: there it is the one that moves the caret.
    await touched();
    await p.page.keyboard.press("Enter");
    await compose("now ");
    assert.equal((await p.written()).value, "Fix the page\nnow  and run it");
    for (let i = 0; i < 5; i++) await p.page.keyboard.press("Backspace");
    assert.equal((await p.written()).value, "Fix the page and run it");
    await p.page.keyboard.type("!");
    await p.wait(60);
    assert.match(await p.words(), /Fix the page! and run it/, "the caret was lost");
    assert.deepEqual(await touched(), [], "the field was touched in the middle of a line");
    // Sent with a word half written: the box is empty at once.
    await clear();
    await p.page.keyboard.type("Run the ");
    await cdp.send("Input.imeSetComposition", {
      text: "tests",
      selectionStart: 5,
      selectionEnd: 5,
    });
    await p.press("Send");
    await p.wait(300);
    assert.equal((await touched())[0], "value ", "what was sent is still in the box");
    // The made-up computer takes nothing, so the words are back, whole.
    assert.equal((await p.written()).value, "Run the tests");
  });
  await phone(browser, "small", { width: 360, height: 640, scheme: "dark" }, async (p) => {
    await p.shot("1-threads");
    await p.press(FIRST);
    assert.match(await p.words(), /Both changes are small/);
    await p.shot("2-chat");
  });
  console.log("phone: all of it held");
} finally {
  await browser.close();
  server.close();
}
