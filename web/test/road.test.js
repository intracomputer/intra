// The whole road as a person takes it (scripts/web-road.sh): the real hub, the relay and the accounts service on this
// machine, and the built page in headless Chromium at a phone's size. A test account signs in, sees the
// made-up chats, sends a message and sees the answer stream, starts a thread and stops it; the relay is cut and comes back; the hub unpairs the phone.
// `PICTURES` names a folder for what each state looks like, dark and light.
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import http from "node:http";
import { createRequire } from "node:module";
import net from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { until, world } from "../../ui/webline/test/world.js";

const { chromium } = createRequire(import.meta.url)("playwright");
const web = fileURLToPath(new URL("..", import.meta.url));
const made = mkdtempSync(join(tmpdir(), "web-road-"));
const pictures = process.env.PICTURES;

const listen = (server, port = 0) =>
  new Promise((done) => server.listen(port, "localhost", () => done(server.address().port)));
async function freePort() {
  const server = net.createServer();
  const port = await listen(server);
  await new Promise((done) => server.close(done));
  return port;
}

/** The relay as the phone reaches it, so that a test can take it away. */
async function wire(to) {
  const sockets = new Set();
  const phones = new Map();
  let down = false;
  let mute = false;
  const server = net.createServer((outer) => {
    if (mute) return void outer.on("error", () => {});
    if (down) return outer.destroy();
    const inner = net.connect(Number(to.port), to.hostname);
    phones.set(outer, inner);
    outer.on("close", () => phones.delete(outer));
    for (const [one, other] of [
      [outer, inner],
      [inner, outer],
    ]) {
      sockets.add(one);
      one.pipe(other);
      one.on("error", () => other.destroy());
      one.on("close", () => (sockets.delete(one), other.destroy()));
    }
  });
  return {
    url: `ws://localhost:${await listen(server)}`,
    cut: () => ((down = true), sockets.forEach((one) => one.destroy())),
    mend: () => (down = mute = false),
    /** It takes a connection from here on, and never says a word. */
    mute: () => ((mute = true), sockets.forEach((one) => one.destroy())),
    /** What the phone sends waits here until `go`; what the computer sends still comes. */
    hold: () => {
      const held = [...phones];
      for (const [outer, inner] of held) outer.unpipe(inner);
      return () => held.forEach(([outer, inner]) => outer.pipe(inner));
    },
    stop: () => (server.close(), sockets.forEach((one) => one.destroy())),
  };
}

let on, relay, front, pages, browser, accountsUrl, pageUrl, chat;

before(
  async () => {
    const [accountsPort, pagePort] = [await freePort(), await freePort()];
    accountsUrl = `http://localhost:${accountsPort}`;
    pageUrl = `http://localhost:${pagePort}`;
    on = await world({ BASE_URL: accountsUrl, WEB_URL: pageUrl });
    // The accounts service as the phone's browser reaches it: every header goes through, cookies and origin too.
    front = http.createServer(async (request, response) => {
      const parts = [];
      for await (const part of request) parts.push(part);
      const { host: _host, connection: _connection, ...headers } = request.headers;
      const answer = await on.service.fetch(request.url, {
        method: request.method,
        redirect: "manual",
        headers: { ...headers, "cf-connecting-ip": "10.9.9.9" },
        body: parts.length ? Buffer.concat(parts) : undefined,
      });
      for (const [name, value] of answer.headers)
        if (name !== "set-cookie") response.setHeader(name, value);
      response.setHeader("set-cookie", answer.headers.getSetCookie());
      response.writeHead(answer.status).end(Buffer.from(await answer.arrayBuffer()));
    });
    await listen(front, accountsPort);
    relay = await wire(new URL(on.relayUrl.replace("ws:", "http:")));
    const dist = join(made, "dist");
    execFileSync(process.execPath, [join(web, "src/build.ts")], {
      env: {
        ...process.env,
        DIST: dist,
        INTRA_ACCOUNTS: accountsUrl,
        INTRA_RELAY: relay.url,
      },
      stdio: "inherit",
    });
    // As Cloudflare serves it, `_headers` and all.
    pages = spawn(
      join(web, "node_modules/.bin/wrangler"),
      [
        "dev",
        "--assets",
        dist,
        "--name",
        "intra-web",
        "--compatibility-date",
        "2026-12-01",
        "--ip",
        "127.0.0.1",
        "--port",
        String(pagePort),
        "--inspector-port",
        String(await freePort()),
      ],
      {
        cwd: made,
        detached: true,
        stdio: process.env.LINE_LOG ? "inherit" : "ignore",
      },
    );
    await until(
      "the page's server",
      () =>
        fetch(pageUrl).then(
          (it) => it.ok,
          () => false,
        ),
      60_000,
    );
    await on.turnOn();
    await on.hub.person("threads.start", {
      provider: "mock",
      cwd: on.dir,
      text: "/say No rate limit",
    });
    chat = await until("a chat", async () => (await on.hub.person("threads.list", {})).threads[0]);
    browser = await chromium.launch();
    if (pictures) mkdirSync(pictures, { recursive: true });
  },
  { timeout: 180_000 },
);

after(async () => {
  await browser?.close();
  if (pages) process.kill(-pages.pid, "SIGTERM");
  relay?.stop();
  front?.close();
  front?.closeAllConnections();
  await on?.stop();
  rmSync(made, { recursive: true, force: true });
});

/** A phone's browser, signed out, with what a test reads off the screen. */
async function phone() {
  const context = await browser.newContext({
    viewport: { width: 390, height: 844 },
    deviceScaleFactor: 2,
    isMobile: true,
    hasTouch: true,
    colorScheme: "dark",
  });
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (message) => message.type() === "error" && errors.push(message.text()));
  // The provider's page: it says yes at once, as `ada`, whose computer the hub is.
  await page.route("https://github.com/login/oauth/authorize**", (route) => {
    const state = new URL(route.request().url()).searchParams.get("state");
    route.fulfill({
      status: 302,
      headers: {
        location: `${accountsUrl}/api/auth/callback/github?code=ada&state=${state}`,
      },
    });
  });
  // The runs of words in the frame the page shows: what a person can read on it (ui/webchat/prove-phone.mjs).
  await page.addInitScript(() => {
    const instantiate = WebAssembly.instantiateStreaming;
    WebAssembly.instantiateStreaming = async (...given) => {
      const made = await instantiate.call(WebAssembly, ...given);
      const wasm = made.instance.exports;
      let handle;
      made.instance = {
        exports: {
          ...wasm,
          open_surface: (...a) => (handle = wasm.open_surface(...a)),
        },
      };
      const loaded = (name) =>
        performance
          .getEntriesByType("resource")
          .find((it) => new RegExp(`/${name}\\.\\w+\\.js$`).test(it.name)).name;
      window.painted = async () => {
        const { readRuns } = await import(loaded("text"));
        const { STRIDE } = await import(loaded("abi"));
        const text = wasm.blood_alloc(1 << 20, 16) >>> 0;
        const runs = wasm.blood_alloc(4096 * STRIDE.run, 16) >>> 0;
        try {
          const bytes = wasm.read_surface_text(handle, text, 1 << 20) >>> 0;
          const n = wasm.read_surface_runs(handle, runs, 4096) >>> 0;
          return readRuns(wasm.memory.buffer, runs, n, text, bytes).map(({ text, x, y, h }) => ({
            text,
            x,
            y: y + h / 2,
          }));
        } finally {
          wasm.blood_free(text, 1 << 20);
          wasm.blood_free(runs, 4096 * STRIDE.run);
        }
      };
      return made;
    };
  });
  const it = {
    page,
    errors,
    context,
    /** The line over the chats, once it says `what`; or no line at all. */
    told: (what, ms) =>
      until(
        `"${what}" over the chats`,
        async () => (await page.locator("#banner").innerText()).includes(what),
        ms,
      ),
    state: () => page.evaluate(() => document.documentElement.dataset.state),
    is: (state, ms) =>
      until(
        `the page's state "${state}"`,
        async () => (await it.state().catch(() => "")) === state,
        ms,
      ).catch(async (error) => {
        const now = await page
          .evaluate(() => [
            location.href,
            document.documentElement.dataset.state,
            document.body.innerText.slice(0, 300),
          ])
          .catch(String);
        throw new Error(`${error.message}: ${now} ${errors}`);
      }),
    words: () =>
      page
        .evaluate(async () => (await window.painted?.())?.map((it) => it.text).join(" ") ?? "")
        .catch(() => ""),
    /** Where a painted word stands. */
    at: (word) =>
      page.evaluate(async (w) => (await window.painted()).find((it) => it.text.includes(w)), word),
    reads: (what, ms) =>
      until(`"${what}" on the screen`, async () => (await it.words()).includes(what), ms),
    controls: () =>
      page.evaluate(() =>
        [...document.querySelectorAll("#access button, #access-overlay button")].map((b) => {
          const r = b.getBoundingClientRect();
          return {
            name: b.ariaLabel ?? "",
            x: r.x + r.width / 2,
            y: r.y + r.height / 2,
          };
        }),
      ),
    /** Signs in at the page it was sent to: that is all there is to it. */
    async enters() {
      await page.goto(`${pageUrl}/`);
      await page.getByRole("button", { name: "Continue with GitHub" }).tap();
      await it.is("up", 30_000);
    },
    async press(label) {
      const one = await until(`a control "${label}"`, async () =>
        (await it.controls()).findLast((c) => c.name === label),
      ).catch(async (error) => {
        throw new Error(`${error.message}: ${(await it.controls()).map((c) => c.name).join(", ")}`);
      });
      await page.touchscreen.tap(one.x, one.y);
    },
    async shot(name) {
      if (!pictures) return;
      for (const colorScheme of ["light", "dark"]) {
        await page.emulateMedia({ colorScheme });
        // The flower behind the words takes its time to open.
        await page.waitForTimeout((await page.locator(".gate:visible").count()) ? 5000 : 500);
        await page.screenshot({
          path: join(pictures, `${name}-${colorScheme}.png`),
        });
      }
    },
  };
  return it;
}

/** A large picture and a film, longer than one piece on the line, as a browser itself makes them. */
async function drawn() {
  const page = await browser.newPage();
  const [png, webm] = await page.evaluate(async () => {
    const canvas = document.createElement("canvas");
    const pen = canvas.getContext("2d");
    const noise = (w, h) => {
      const all = pen.createImageData(w, h);
      for (let i = 0; i < all.data.length; i++)
        all.data[i] = i % 4 === 3 ? 255 : Math.random() * 256;
      pen.putImageData(all, 0, 0);
    };
    const text = async (blob) => {
      const bytes = new Uint8Array(await blob.arrayBuffer());
      let out = "";
      for (let i = 0; i < bytes.length; i += 32768)
        out += String.fromCharCode(...bytes.subarray(i, i + 32768));
      return btoa(out);
    };
    [canvas.width, canvas.height] = [1600, 1000];
    noise(1600, 1000);
    pen.fillStyle = "#e11d48";
    pen.fillRect(200, 200, 1200, 600);
    const png = await text(await new Promise((done) => canvas.toBlob(done)));
    [canvas.width, canvas.height] = [640, 360];
    const film = new MediaRecorder(canvas.captureStream(30), { videoBitsPerSecond: 6_000_000 });
    const parts = [];
    film.ondataavailable = ({ data }) => parts.push(data);
    film.start();
    for (const until = performance.now() + 2000; performance.now() < until;) {
      noise(640, 360);
      await new Promise(requestAnimationFrame);
    }
    film.stop();
    await new Promise((done) => (film.onstop = done));
    return [png, await text(new Blob(parts))];
  });
  await page.close();
  return [png, webm].map((it) => Buffer.from(it, "base64"));
}

/** What a reply names shows in it, and large at a press; what isn't there says so. */
async function seesPictures(it) {
  const { page } = it;
  const [png, webm] = await drawn();
  assert.ok(Math.min(png.length, webm.length) > 400_000, `made ${png.length} and ${webm.length}`);
  writeFileSync(join(on.dir, "big.png"), png);
  writeFileSync(join(on.dir, "film.webm"), webm);
  await on.hub.person("threads.send", {
    threadId: chat.id,
    text: "/say Before\n\n![Gone](gone.png)\n\n![Walk](film.webm)\n\n![Dashboard](big.png)\n\nAfter",
  });
  await it.reads("After", 30_000);
  await until("the word for one that isn't there", async () =>
    /unavailable/i.test(await it.words()),
  );
  await page.waitForTimeout(3000);
  await it.shot("6-pictures");
  const close = () => page.getByRole("button", { name: "Close" }).tap();
  const opened = (what) =>
    page.waitForFunction((it) => document.querySelector(`#large ${it}`), what, { timeout: 20_000 });
  await it.press("Preview Dashboard");
  await opened("img");
  // The small copy first, then the picture itself.
  await page.waitForFunction(() => document.querySelector("#large img").naturalWidth === 1600);
  await it.shot("7-large");
  await close();
  await it.press("Play Walk");
  await opened("video");
  await page.waitForFunction(() => document.querySelector("#large video").currentTime > 0.3);
  await it.shot("8-film");
  await close();
}

test(
  "a phone signs in, is in its chats live, crosses a break, and is told when it is removed",
  { timeout: 180_000 },
  async () => {
    const it = await phone();
    const { page } = it;

    await page.goto(`${pageUrl}/`);
    // Straight to where a person signs in. Who comes back without having done so is not sent round again.
    await page.waitForURL(`${accountsUrl}/web`);
    await it.shot("2-sign-in");
    await page.goto(`${pageUrl}/`);
    await it.is("signin");
    await it.shot("2-signed-out");
    await page.getByRole("button", { name: "Sign in" }).tap();
    await page.getByRole("button", { name: "Continue with GitHub" }).tap();
    // The computer is found by the account, and lets in whoever is signed in to it.
    await it.is("up", 30_000);
    assert.equal(await page.evaluate(() => sessionStorage.length), 0);
    // Nothing a script can read holds a credential: no cookie here, and the two things kept are the keys.
    assert.equal(await page.evaluate(() => document.cookie + JSON.stringify(localStorage)), "{}");
    assert.equal((await on.hub.person("phone.get")).devices.length, 1);

    await it.reads(chat.title, 30_000);
    await it.shot("3-chats");
    await it.press(chat.title);
    await it.reads("/say No rate limit");

    // A message from the phone, and the answer as it comes.
    // The chat slides in: a finger waits for the box to stand.
    await page.waitForTimeout(800);
    // The model of this chat, picked in the hand from what the computer has.
    await it.press("Mock 1");
    await it.reads("Mock Nine");
    await it.shot("3b-models");
    await it.press("Mock Nine");
    await until("the picked model", async () =>
      (await on.hub.person("threads.list", {})).threads.some(
        (t) => t.id === chat.id && t.model === "mock-nine",
      ),
    );
    // The sheet goes down.
    await page.waitForTimeout(500);
    const box = await until("the box", () => it.at("Ask anything"));
    await page.touchscreen.tap(box.x + 20, box.y);
    await until("the keyboard", () =>
      page.evaluate(() => document.activeElement === document.getElementById("written")),
    );
    await page.keyboard.type("/stream 8");
    await it.press("Send");
    await it.reads("/stream 8");
    const sizes = [];
    for (let i = 0; i < 4; i++) {
      await page.waitForTimeout(900);
      sizes.push((await it.words()).length);
    }
    assert.ok(sizes[3] > sizes[0], `the answer did not stream: ${sizes}`);
    await it.shot("4-streaming");

    // A break that is over before anybody could read of it says nothing.
    await page.evaluate(() => {
      window.told = 0;
      new MutationObserver(() => {
        if (!document.getElementById("banner").hidden) window.told++;
      }).observe(document.getElementById("banner"), { attributes: true, childList: true });
    });
    relay.cut();
    await page.waitForTimeout(500);
    relay.mend();
    await page.evaluate(() => dispatchEvent(new Event("online")));
    await page.waitForTimeout(3500);
    assert.equal(await page.evaluate(() => window.told), 0, "a short break was told");
    relay.cut();
    await it.is("connecting");
    assert.equal(await page.locator("#banner").innerText(), "Connecting again…");
    const still = await it.words();
    assert.match(still, /word\d+ word\d+/, `the screen went when the line did: ${still}`);
    await it.shot("5-connecting-again");
    await on.hub.person("threads.send", {
      threadId: chat.id,
      text: "/say Said while the phone was away.",
    });
    relay.mend();
    await it.is("up", 90_000);
    await it.reads("Said while the phone was away.", 30_000);

    await seesPictures(it);

    // Opened again, it goes straight to the chats.
    await page.reload();
    await it.is("up", 30_000);
    await it.reads(chat.title);

    // A new thread from the phone runs as the newest one does, in its folder; Stop ends its answer.
    await it.press("New thread");
    await page.waitForTimeout(800);
    await it.reads("What should the agent do");
    // It is there to be written: the keyboard comes with it.
    await until("the keyboard", () =>
      page.evaluate(() => document.activeElement === document.getElementById("written")),
    );
    await page.keyboard.type("/stream 90");
    await it.shot("5b-new-thread");
    await it.press("Send");
    const begun = await until("the phone's thread", async () =>
      (await on.hub.person("threads.list", {})).threads.find(
        (t) => t.id !== chat.id && t.status === "running",
      ),
    );
    assert.deepEqual(
      [begun.provider, begun.cwd, begun.permission],
      [chat.provider, chat.cwd, chat.permission],
    );
    await it.reads("word3", 30_000);
    await it.press("Stop");
    await until("the answer's end", async () =>
      (await on.hub.person("threads.list", {})).threads.some(
        (t) => t.id === begun.id && t.status !== "running",
      ),
    );
    assert.doesNotMatch(await it.words(), /word89/, "the answer ran to its end");

    // The computer's Intra turns the line off, and on again. What was being written is there, and is saved once it can be.
    const ask = await until("the box", () => it.at("Ask anything"));
    await page.touchscreen.tap(ask.x + 20, ask.y);
    await page.keyboard.type("Half a thought");
    await on.hub.person("phone.line", { on: false });
    await it.is("away");
    // Longer than a draft takes to be saved.
    await page.waitForTimeout(3000);
    assert.equal(await it.state(), "away");
    await it.shot("6-computer-off");
    await on.hub.person("phone.line", { on: true });
    await on.up();
    await it.is("up", 90_000);
    await it.reads("Half a thought");
    await until("the saved draft", async () =>
      JSON.stringify(
        await on.hub.person("data.get", { plugin: "code", key: `drafts/${begun.id}` }),
      ).includes("Half a thought"),
    );

    // The relay has carried its most for today.
    let spent = true;
    await page.routeWebSocket(/\/v1\/session\//, (socket) =>
      spent ? socket.close({ code: 4010, reason: "today's limit" }) : socket.connectToServer(),
    );
    await page.reload();
    await it.is("spent");
    await page.getByText(/They can connect again at \d/).waitFor();
    await it.shot("6b-spent");
    spent = false;
    await page.getByRole("button", { name: "Try again" }).tap();
    await it.is("up");

    const [device] = (await on.hub.person("phone.get")).devices;
    await on.hub.person("phone.unpair", { id: device.id });
    await it.is("removed");
    await it.shot("7-removed");
    await page.reload();
    await it.is("removed", 30_000);

    // Removed, it needs another sign-in.
    await page.getByRole("button", { name: "Sign in" }).tap();
    await page.getByRole("button", { name: "Continue with GitHub" }).tap();
    await until(
      "the phone again",
      async () => (await on.hub.person("phone.get")).devices.length === 1,
      30_000,
    );

    // The computer signs in anew: the same key by another session, which the phone finds by itself.
    const before = on.computer().session;
    await on.remove();
    await on.turnOn();
    assert.notEqual(on.computer().session, before);
    await page.reload();
    await on.hub.person("threads.start", {
      provider: "mock",
      cwd: on.dir,
      text: "/say Signed in anew",
    });
    await it.reads("/say Signed in anew", 60_000);
    assert.deepEqual(
      it.errors.filter((e) => !/WebSocket|Failed to load resource|WebGPU/.test(e)),
      [],
    );
    await it.context.close();
  },
);

test(
  "what keeps a phone from its chats is said, and it is back by itself soon after that is over",
  { timeout: 120_000 },
  async () => {
    const it = await phone();
    const { page } = it;
    const join = /\/v1\/sessions\/[^/]+\/join$/;
    await it.enters();
    // Nobody presses anything or looks away: no wake but its own.
    const comes = () => it.is("up", 17_000);

    relay.cut();
    await it.told("Can't reach Intra's servers.", 12_000);
    await it.shot("8-no-relay");
    relay.mend();
    await comes();

    relay.mute();
    await it.told("Can't reach Intra's servers.", 25_000);
    relay.mend();
    await comes();

    // No network at all, with the page opened anew.
    await page.route(join, (route) => route.abort("internetdisconnected"));
    await page.reload();
    await it.told("No connection. Check your internet.", 15_000);
    await it.shot("8-no-network");
    // A press tries at once, and says that it does.
    const tried = page.waitForRequest(join, { timeout: 2000 });
    await page.getByRole("button", { name: "Try again" }).tap();
    await tried;
    await it.told("Connecting again…", 1000);
    await it.told("No connection. Check your internet.", 12_000);
    await page.unroute(join);
    await comes();

    // The computer's Intra has no line, as a version without it: opened anew, it says so as well.
    await on.hub.person("phone.line", { on: false });
    await page.reload();
    await it.told("Can't reach your computer. Is Intra open?", 10_000);
    assert.equal(await page.getByRole("button", { name: "Try again" }).count(), 0);
    await it.shot("8-no-computer");
    await on.hub.person("phone.line", { on: true });
    await on.up();
    await comes();
    await it.context.close();
  },
);

test(
  "in the hand it does what the window does: the chat's menu, its changes and files, a shell, and Settings",
  { timeout: 120_000 },
  async () => {
    const it = await phone();
    const { page } = it;
    const repo = join(made, "walk");
    const git = (...args) => execFileSync("git", ["-C", repo, ...args], { stdio: "ignore" });
    mkdirSync(repo);
    git("init", "-b", "main");
    writeFileSync(join(repo, "hello.txt"), "one\ntwo\n");
    git("add", ".");
    git("-c", "user.name=Ada", "-c", "user.email=ada@example.com", "commit", "-m", "first");
    writeFileSync(join(repo, "hello.txt"), "one\nthree\n");
    await on.hub.person("threads.start", {
      provider: "mock",
      cwd: repo,
      text: "/say Walk with me",
    });
    await it.enters();
    await it.reads("/say Walk with me", 30_000);
    await it.press("/say Walk with me");
    const menu = "Thread actions: /say Walk with me";
    const typing = () =>
      page.evaluate(() => document.activeElement === document.getElementById("written"));
    const has = (label) =>
      until(`"${label}"`, async () => (await it.controls()).some((c) => c.name === label));

    // What the agent may do without asking, in a chat that is there already.
    await it.press("Mock 1");
    await it.shot("w0-models");
    await it.press("Permissions: Full access");
    await it.press("Ask first");
    await until("the picked permission", async () =>
      (await on.hub.person("threads.list", {})).threads.some(
        (t) => t.cwd === repo && t.permission === "ask",
      ),
    );
    await it.shot("w0-permission");
    while ((await it.words()).includes("Permissions")) {
      await page.touchscreen.tap(195, 120);
      await page.waitForTimeout(700);
    }

    await it.press(menu);
    for (const one of ["Changes", "Files", "Shell", "PR", "Settle", "Pin", "Rename", "Delete"])
      await has(one);
    await it.shot("w1-menu");
    // More is a sheet over it, and what was under the finger there is not pressed.
    await it.press("More");
    await has("Archive");
    await page.waitForTimeout(500);
    await it.shot("w1-more");
    assert.ok(!(await on.hub.person("threads.list", {})).threads.some((t) => t.archived));
    await page.touchscreen.tap(195, 60);
    await page.waitForTimeout(700);

    const beside = async (one) => {
      await it.press(menu);
      await has(one);
      await page.waitForTimeout(500);
      await it.press(one);
      await page.waitForTimeout(700);
    };
    await beside("Changes");
    await it.reads("hello.txt");
    await it.reads("three");
    await it.shot("w2-changes");
    // The commit, from its sheet: every file is in it until one is left out.
    await it.press("Commit");
    await it.reads("Commit to main");
    await it.reads("Commit 1 file");
    await page.waitForTimeout(500);
    const what = await until("the message", () => it.at("What changed, and why"));
    await page.touchscreen.tap(what.x, what.y);
    await until("the keyboard", typing);
    await page.keyboard.type("Say three");
    await it.shot("w2-commit");
    await it.press("Commit 1 file");
    await until("the commit", async () =>
      execFileSync("git", ["-C", repo, "log", "-1", "--format=%s"], { encoding: "utf8" }).includes(
        "Say three",
      ),
    );
    await it.reads("Nothing to commit");
    await it.shot("w2-committed");
    await it.press("Back");
    await page.waitForTimeout(700);
    await beside("Files");
    await it.reads("hello.txt");
    await it.shot("w2-files");
    await it.press("Back");
    await page.waitForTimeout(700);

    // A shell on the computer. Its keys leave the phone's keyboard up, and Ctrl holds for one letter.
    await beside("Shell");
    await until("the keyboard", typing);
    await it.reads("walk");
    await page.keyboard.type("echo no");
    await it.press("ctrl");
    assert.ok(await typing(), "a key of the shell shut the keyboard");
    await page.keyboard.type("c");
    await page.keyboard.type("echo $((40+2))x hel");
    await it.press("tab");
    await it.reads("hello.txt");
    await page.keyboard.press("Enter");
    await it.reads("42x hello.txt");
    assert.ok(await typing(), "the shell let go of the keyboard");
    await it.shot("w3-shell");

    // Settings are the window's, but for what is about the computer's own browser.
    for (const one of ["Back", "Back", "Settings"]) {
      await it.press(one);
      // The screen slides.
      await page.waitForTimeout(700);
    }
    await has("Providers");
    assert.ok(!(await it.controls()).some((c) => c.name === "Browser"));
    await it.shot("w4-settings");
    await it.press("Appearance");
    await it.press("Color 3");
    await until("the picked colour", async () =>
      JSON.stringify(await on.hub.person("theme.get", {})).includes("accent"),
    );
    await it.shot("w5-appearance");
    await it.context.close();
  },
);

test(
  "a question asked far above what is loaded shows its panel, and once answered never comes back",
  { timeout: 90_000 },
  async () => {
    const it = await phone();
    const { page } = it;
    const { ready } = on.hub;
    const asks = "Delete the old build?";
    const panel = "Submit answer";
    const as = async (path, bearer, body) =>
      (
        await fetch(ready.url + path, {
          method: "POST",
          headers: { authorization: `Bearer ${bearer}` },
          body: JSON.stringify(body),
        })
      ).json();
    const now = async () =>
      (await on.hub.person("threads.list", {})).threads.find((t) => t.title === "Old builds");
    const idle = () => until("the end of its work", async () => (await now())?.status === "idle");
    await on.hub.person("threads.start", {
      provider: "mock",
      cwd: on.dir,
      title: "Old builds",
      text: "/say Hello",
    });
    await idle();
    const { id } = await now();
    const { token } = await as("/mcp/token", ready.person, { thread: id });
    await as("/mcp", token, {
      jsonrpc: "2.0",
      id: 1,
      method: "tools/call",
      params: { name: "ask_person", arguments: { question: asks, options: ["Yes", "No"] } },
    });
    await until("the question", async () => (await now()).pendingRequest === "input");
    for (const text of ["/longthread 150", "/say A new turn"]) {
      await on.hub.person("threads.send", { threadId: id, text });
      await idle();
    }

    await it.enters();
    await it.reads("Old builds", 30_000);
    await it.press("Old builds");
    await it.reads("A new turn");
    await it.reads(asks);
    await it.reads(panel);
    await page.waitForTimeout(800);
    await it.shot("q1-asked");

    // The answer is on its way for long, and the chat moves on under it, still asking as the computer sees it.
    const go = relay.hold();
    await it.press("Yes");
    await until("the panel to go", async () => !(await it.words()).includes(panel), 2_000);
    let back = 0;
    const watch = async (ms) => {
      for (const end = Date.now() + ms; Date.now() < end; await page.waitForTimeout(20))
        if ((await it.words()).includes(panel)) back++;
    };
    await on.hub.person("threads.send", { threadId: id, text: "/say Meanwhile" });
    await watch(2500);
    assert.match(await it.words(), /Meanwhile/, "the chat stood still");
    assert.equal((await now()).pendingRequest, "input", "the answer was not held");
    await it.shot("q2-on-its-way");
    go();
    await until("the answer at the computer", async () => !(await now()).pendingRequest);
    await watch(2500);
    assert.equal(back, 0, "the panel came back");
    await it.shot("q3-answered");
    await it.context.close();
  },
);

test(
  "an account with no computer says how to connect one, and one with several asks which",
  { timeout: 90_000 },
  async () => {
    const it = await phone();
    const { page } = it;
    let has = [];
    let status = 503;
    await page.route(`${accountsUrl}/v1/computers`, (route) =>
      route.fulfill({
        status,
        json: { computers: has },
        headers: {
          "access-control-allow-origin": pageUrl,
          "access-control-allow-credentials": "true",
        },
      }),
    );
    await page.goto(`${pageUrl}/`);
    await it.is("service", 10_000);
    await it.shot("1-no-service");
    status = 200;
    await page.getByRole("button", { name: "Try again" }).tap();
    await it.is("none", 2000);
    await it.shot("1-no-computer");
    const key = "A".repeat(43);
    has = ["Ada's MacBook Pro", "Studio"].map((name, i) => ({ session: `s${i}`, name, key }));
    // It was only looked at: the page goes on by itself.
    await it.is("pick", 15_000);
    await it.shot("1-which-computer");
    await page.getByRole("button", { name: "Studio" }).tap();
    await page.waitForURL(`${accountsUrl}/web`);
    await it.context.close();
  },
);

test("the page is served with its headers, and its files are kept while its index is not", async () => {
  const index = await fetch(`${pageUrl}/`);
  const policy = index.headers.get("content-security-policy");
  assert.match(policy, /script-src 'self' 'wasm-unsafe-eval';/);
  assert.match(policy, /frame-ancestors 'none'/);
  assert.doesNotMatch(policy, /unsafe-inline|unsafe-eval'[^;]*unsafe-eval|\*/);
  assert.equal(index.headers.get("referrer-policy"), "no-referrer");
  assert.equal(index.headers.get("cache-control"), "no-store, no-transform");
  const script = /src="(main\.\w+\.js)"/.exec(await index.text())[1];
  assert.match((await fetch(`${pageUrl}/${script}`)).headers.get("cache-control"), /immutable/);
});
