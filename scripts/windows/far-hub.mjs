#!/usr/bin/env node
// far-hub.mjs: a test's hub that runs on the Windows machine, for a test that runs here and thinks it started one (INTRA_TEST_HUB:
// ui/webline/test/road.test.js, web/test/road.test.js). road.py is its other end there, over SSH. The addresses of this machine that
// the hub is told (the relay, the accounts service) are led back here, and what it keeps of the line stands in the test's root.
//
//   WINDOWS_SSH="-F <config> <name>" INTRA_TEST_HUB=scripts/windows/far-hub.mjs node --test …
import { execFileSync, spawn } from "node:child_process";
import { createHash } from "node:crypto";
import {
  chmodSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import http from "node:http";
import net from "node:net";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import readline from "node:readline";

const there = "D:\\intra\\line";
const ssh = process.env.WINDOWS_SSH.split(" ");
const made = mkdtempSync(join(tmpdir(), "far-"));
const control = ["-o", `ControlPath=${made}/c`];
const master = spawn("ssh", [...control, "-M", "-N", "-o", "ServerAliveInterval=5", ...ssh], {
  stdio: "ignore",
});
const end = (code) => {
  runner?.kill();
  master.kill();
  rmSync(made, { recursive: true, force: true });
  process.exit(code);
};
let runner;
for (const signal of ["SIGTERM", "SIGINT"]) process.on(signal, () => end(1));

const pause = (ms) => new Promise((done) => setTimeout(done, ms));
async function again(what) {
  for (let i = 0; ; i++) {
    try {
      return await what();
    } catch (error) {
      if (i > 100) throw error;
      await pause(150);
    }
  }
}
const forward = (...how) =>
  execFileSync("ssh", [...control, "-O", "forward", ...how, ...ssh], { stdio: "ignore" });
const led = new Set();
/** An address of this machine in what the hub is told means this machine there too. */
function leadBack(body) {
  for (const [, port] of body.matchAll(/(?:https|wss):\/\/(?:localhost|127\.0\.0\.1):(\d+)/g)) {
    if (led.has(port)) continue;
    forward("-R", `localhost:${port}:localhost:${port}`);
    led.add(port);
  }
}
async function freePort() {
  const server = net.createServer();
  await new Promise((done) => server.listen(0, "127.0.0.1", done));
  const { port } = server.address();
  await new Promise((done) => server.close(done));
  return port;
}

const input = readline.createInterface({ input: process.stdin })[Symbol.asyncIterator]();
const { Config: config } = JSON.parse((await input.next()).value);
const dir = dirname(config.Root);
const port = 20000 + Math.floor(Math.random() * 20000);
const here = await freePort();
await again(() => forward("-L", `127.0.0.1:${here}:127.0.0.1:${port}`));
const tools = `${there}\\engine\\scripts\\windows`;
runner = spawn(
  "ssh",
  [
    ...control,
    ...ssh,
    `powershell -NoProfile -ExecutionPolicy Bypass -File ${tools}\\run-as-person.ps1 -Exe ${there}\\py\\Scripts\\python.exe -Folder ${there}\\build -Arguments "-I -X utf8 ${tools}\\road.py ${port}" -Seconds 900`,
  ],
  { stdio: ["ignore", "pipe", "ignore"] },
);
runner.stdout.on("data", (some) => process.env.LINE_LOG && process.stderr.write(some));

// A hub that starts again dials what it kept, and nobody tells it an address anew.
const kept = join(config.Root, "remote", "line.json");
if (existsSync(kept)) leadBack(readFileSync(kept, "utf8"));

const base64 = (file) => readFileSync(file).toString("base64");
const first = {
  name: createHash("sha256").update(config.Root).digest("hex").slice(0, 12),
  config,
  "ca.pem": base64(process.env.SSL_CERT_FILE),
  "ca.der": base64(join(dir, "ca.der")),
};
// SSH takes the connection before anybody listens there, and closes it: only an answer shows that one does.
const { socket, lines, at } = await again(async () => {
  const socket = net.connect(here, "127.0.0.1");
  socket.on("error", () => {});
  socket.write(`${JSON.stringify(first)}\n`);
  const lines = readline.createInterface({ input: socket })[Symbol.asyncIterator]();
  const said = await lines.next();
  if (said.done) throw new Error("nobody listens on the Windows machine");
  return { socket, lines, at: JSON.parse(said.value).at };
});
const tell = (it) => socket.write(`${JSON.stringify(it)}\n`);

const put = new Map();
/** What the test wrote for the hub to show. */
async function carry() {
  for (const name of readdirSync(dir)) {
    if (!/\.(png|webm)$/.test(name) || put.has(name)) continue;
    await new Promise((done) => {
      put.set(name, done);
      tell({ put: name, data: base64(join(dir, name)) });
    });
  }
}

/** The hub's own address, as the test calls it: what it says goes there with this machine's names put right. */
async function front(url) {
  const to = new URL(url);
  const near = await freePort();
  forward("-L", `127.0.0.1:${near}:127.0.0.1:${to.port}`);
  const server = http.createServer(async (request, response) => {
    // As bytes until it is whole: a letter may be cut between two pieces.
    const parts = [];
    for await (const more of request) parts.push(more);
    let body = Buffer.concat(parts).toString();
    leadBack(body);
    await carry();
    body = body.replaceAll(JSON.stringify(dir).slice(1, -1), JSON.stringify(at).slice(1, -1));
    const passed = http.request(
      {
        host: "127.0.0.1",
        port: near,
        method: request.method,
        path: request.url,
        headers: {
          authorization: request.headers.authorization,
          host: to.host,
          "content-length": Buffer.byteLength(body),
        },
      },
      (answer) => {
        response.writeHead(answer.statusCode, answer.headers);
        answer.pipe(response);
      },
    );
    passed.on("error", () => response.destroy());
    passed.end(body);
  });
  await new Promise((done) => server.listen(0, "127.0.0.1", done));
  return `http://127.0.0.1:${server.address().port}`;
}

(async () => {
  for await (const line of input) {
    const it = JSON.parse(line);
    tell("hold" in it ? it : { stdin: line });
  }
})();
for await (const line of lines) {
  const it = JSON.parse(line);
  if ("stderr" in it) process.stderr.write(`${it.stderr}\n`);
  if ("stdout" in it) {
    const said = JSON.parse(it.stdout);
    if (said.url) said.url = await front(said.url);
    process.stdout.write(`${JSON.stringify(said)}\n`);
  }
  if ("file" in it) {
    const to = join(config.Root, "remote");
    mkdirSync(to, { recursive: true });
    writeFileSync(join(to, it.file), Buffer.from(it.data, "base64"), { mode: 0o600 });
    chmodSync(join(to, it.file), 0o600);
  }
  if ("hold" in it) process.stdout.write("{}\n");
  if ("put" in it) put.get(it.put)?.();
  if ("exit" in it) end(it.exit);
}
end(1);
