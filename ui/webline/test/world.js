// The whole road on this machine: the real hub, the real relay and accounts service in Miniflare, both behind TLS with a certificate
// of this run alone, and made-up chats by the scripted provider. scripts/line-road.sh builds what it starts.
import { execFileSync, spawn } from "node:child_process";
import { createHash, generateKeyPairSync, sign } from "node:crypto";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync } from "node:fs";
import https from "node:https";
import net from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import readline from "node:readline";
import tls from "node:tls";
import { fileURLToPath } from "node:url";
import { accounts, addDevice, relayKeys, signIn } from "../../../accounts/test/harness.js";
import { relay } from "../../../relay/test/harness.js";

const repo = fileURLToPath(new URL("../../../", import.meta.url));

export async function until(what, look, ms = 20_000) {
  const end = Date.now() + ms;
  for (;;) {
    const found = await look();
    if (found) return found;
    if (Date.now() > end) throw new Error(`no ${what}`);
    await new Promise((done) => setTimeout(done, 30));
  }
}

/** A relay of a test's own, with the certificate the hub trusts: it takes every WebSocket, then does with it what `then` says. */
export async function strangeRelay(made, then) {
  const open = new Set();
  const server = net.createServer((raw) => {
    open.add(raw);
    raw.on("error", () => {});
    const socket = new tls.TLSSocket(raw, {
      isServer: true,
      key: made.key,
      cert: made.cert,
      minVersion: "TLSv1.3",
    });
    socket.on("error", () => {});
    let head = "";
    const hear = (some) => {
      head += some;
      if (!head.includes("\r\n\r\n")) return;
      socket.off("data", hear);
      const accept = createHash("sha1")
        .update(`${/sec-websocket-key: (.*)\r/i.exec(head)[1]}258EAFA5-E914-47DA-95CA-C5AB0DC85B11`)
        .digest("base64");
      socket.write(
        `HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ${accept}\r\n\r\n`,
      );
      then(socket, raw);
    };
    socket.on("data", hear);
  });
  await new Promise((done) => server.listen(0, "localhost", done));
  return {
    url: `wss://localhost:${server.address().port}`,
    stop: () => (server.close(), open.forEach((one) => one.destroy())),
  };
}

/** A certificate for `localhost`, and who signed it, which nothing but this run trusts. */
function certificate(dir) {
  const openssl = (...args) => execFileSync("openssl", args, { cwd: dir, stdio: "ignore" });
  openssl(
    "req",
    "-x509",
    "-newkey",
    "ec",
    "-pkeyopt",
    "ec_paramgen_curve:P-256",
    "-nodes",
    "-keyout",
    "ca.key",
    "-out",
    "ca.pem",
    "-days",
    "2",
    "-subj",
    "/CN=a test's own",
  );
  openssl(
    "req",
    "-newkey",
    "ec",
    "-pkeyopt",
    "ec_paramgen_curve:P-256",
    "-nodes",
    "-keyout",
    "its.key",
    "-out",
    "its.csr",
    "-subj",
    "/CN=localhost",
  );
  execFileSync(
    "sh",
    [
      "-c",
      "printf 'subjectAltName=DNS:localhost\\nextendedKeyUsage=serverAuth' > ext && openssl x509 -req -in its.csr -CA ca.pem -CAkey ca.key -CAcreateserial -days 2 -extfile ext -out its.pem",
    ],
    { cwd: dir, stdio: "ignore" },
  );
  openssl("x509", "-in", "ca.pem", "-outform", "der", "-out", "ca.der");
  return {
    ca: join(dir, "ca.pem"),
    der: join(dir, "ca.der"),
    key: readFileSync(join(dir, "its.key")),
    cert: readFileSync(join(dir, "its.pem")),
  };
}

export async function world() {
  const dir = mkdtempSync(join(tmpdir(), "line-"));
  const made = certificate(dir);
  const service = await accounts();
  const passing = await relay({
    KEYS: JSON.stringify({ test: relayKeys.publicKey.export({ format: "jwk" }).x }),
  });

  // The accounts service over https. `bend` may change an answer on its way to the hub.
  const front = { asked: [], bend: (_path, json) => json };
  const visitor = service.visitor();
  const web = https.createServer(made, (request, response) => {
    let body = "";
    request.on("data", (more) => (body += more));
    request.on("end", async () => {
      front.asked.push(request.url);
      const headers = request.headers.authorization
        ? { authorization: request.headers.authorization }
        : {};
      const it = await visitor.request(request.url, {
        method: request.method,
        body: body || undefined,
        headers,
        origin: undefined,
      });
      response.writeHead(it.status, { "content-type": "application/json" });
      response.end(it.json ? JSON.stringify(front.bend(request.url, it.json)) : it.text);
    });
  });
  // The relay over TLS, passed on byte for byte.
  const sockets = new Set();
  const door = tls.createServer({ ...made, minVersion: "TLSv1.3" }, (outer) => {
    const inner = net.connect(Number(passing.url.port), passing.url.hostname);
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
  // One that shows a certificate nobody here signed.
  mkdirSync(join(dir, "other"));
  const stray = tls.createServer(certificate(join(dir, "other")), (socket) =>
    socket.on("error", () => {}),
  );
  const listen = (server) =>
    new Promise((done) => server.listen(0, "localhost", () => done(server.address().port)));
  const [webPort, doorPort, strayPort] = [
    await listen(web),
    await listen(door),
    await listen(stray),
  ];

  const plugins = join(dir, "plugins");
  mkdirSync(plugins);
  for (const id of ["agents", "git"]) symlinkSync(join(repo, "plugins", id), join(plugins, id));
  const root = join(dir, "root");
  const hub = await startHub({
    root,
    plugins,
    ca: made.ca,
    trust: `localhost ${made.der}`,
  });

  const { browser } = await signIn(service, "ada");
  const it = {
    dir,
    root,
    hub,
    front,
    made,
    relayUrl: passing.url.href.replace("http", "ws").replace(/\/$/, ""),
    accountsUrl: `https://localhost:${webPort}`,
    secureRelayUrl: `wss://localhost:${doorPort}`,
    /** The same relay by a name its certificate hasn't, and another whose certificate is nobody's. */
    wrongRelayUrls: [`wss://127.0.0.1:${doorPort}`, `wss://localhost:${strayPort}`],
    /** Every connection to the relay through TLS breaks: the hub's. */
    cut: () => sockets.forEach((one) => one.destroy()),
    /** A device of the same person, as a phone's page has it. */
    device: (name = "Phone") => addDevice(service, browser, name),
    restart: async () => {
      await it.hub.stop();
      it.hub = await startHub({
        root,
        plugins,
        ca: made.ca,
        trust: `localhost ${made.der}`,
      });
    },
    /** The person turns the line on, and lets the hub in at the service's page. */
    turnOn: async () => {
      await it.hub.person("phone.line", {
        on: true,
        accounts: it.accountsUrl,
        relay: it.secureRelayUrl,
      });
      const { line } = await until("code", async () => {
        const now = await it.hub.person("phone.get");
        return now.line.state === "signing-in" && now.line.code ? now : null;
      });
      await browser.request(`/device?user_code=${line.code}`);
      const approved = await browser.request("/api/auth/device/approve", {
        method: "POST",
        body: { userCode: line.code },
      });
      if (approved.status !== 200) throw new Error(approved.text);
      return it.up();
    },
    up: () =>
      until("line", async () =>
        (await it.hub.person("phone.get")).line.state === "on" ? true : null,
      ),
    stop: async () => {
      await it.hub.stop();
      it.cut();
      web.close();
      web.closeAllConnections();
      door.close();
      stray.close();
      await Promise.all([service.stop(), passing.stop()]);
      rmSync(dir, { recursive: true, force: true });
    },
  };
  return it;
}

async function startHub({ root, plugins, ca, trust }) {
  const program = process.env.INTRA_TEST_HUB;
  if (!program) throw new Error("INTRA_TEST_HUB names no hub: scripts/line-road.sh");
  // No proxy between it and this machine. `INTRA_TEST_TRUST` is for the Mac, which reads no certificate file.
  const env = {
    PATH: process.env.PATH,
    HOME: join(root, "home"),
    SSL_CERT_FILE: ca,
    INTRA_TEST_TRUST: trust,
    no_proxy: "localhost",
  };
  const child = spawn(program, [], { env, stdio: ["pipe", "pipe", "pipe"] });
  const log = [];
  readline.createInterface({ input: child.stderr }).on("line", (line) => {
    log.push(line);
    if (process.env.LINE_LOG) console.error(line);
  });
  const said = readline.createInterface({ input: child.stdout })[Symbol.asyncIterator]();
  const config = {
    Listen: "127.0.0.1:0",
    Contract: join(repo, "contract/generated"),
    Root: root,
    Plugins: plugins,
    Path: process.env.PATH,
    Env: { "": ["INTRA_AGENTS_MOCK=1"] },
  };
  child.stdin.write(`${JSON.stringify({ Config: config })}\n`);
  const ready = JSON.parse((await said.next()).value);
  if (ready.error) throw new Error(`${ready.error}\n${log.join("\n")}`);
  const gone = new Promise((done) =>
    child.on("exit", (code, signal) =>
      done(process.env.LINE_LOG && console.error("hub ended", code, signal)),
    ),
  );
  return {
    log,
    ready,
    pid: child.pid,
    /** What the person asks at the hub itself. */
    person: async (method, params = {}) => {
      const answer = await fetch(`${ready.url}/rpc`, {
        method: "POST",
        headers: { authorization: `Bearer ${ready.person}` },
        body: JSON.stringify({ jsonrpc: "2.0", id: 1, method, params }),
      });
      const { result, error } = await answer.json();
      if (error) throw new Error(`${method}: ${error.message}`);
      return result;
    },
    stop: async () => {
      child.stdin.write(`${JSON.stringify({ op: "close" })}\n`);
      const late = setTimeout(() => child.kill("SIGKILL"), 10_000);
      await gone;
      clearTimeout(late);
    },
  };
}

const b64 = (it) => Buffer.from(JSON.stringify(it)).toString("base64url");

/** A relay token as the accounts service signs it, with what a test needs changed. */
export function token(claims, key = relayKeys.privateKey) {
  const now = Math.floor(Date.now() / 1000);
  const body = `${b64({ alg: "EdDSA", typ: "JWT", kid: "test" })}.${b64({ iat: now, exp: now + 900, ...claims })}`;
  return `${body}.${sign(null, Buffer.from(body), key).toString("base64url")}`;
}

/** A key as `ownKey` makes it, for a client that is no browser. */
export function newKey() {
  const { publicKey, privateKey } = generateKeyPairSync("x25519");
  const raw = Buffer.from(publicKey.export({ format: "jwk" }).x, "base64url");
  return crypto.subtle
    .importKey("pkcs8", privateKey.export({ type: "pkcs8", format: "der" }), "X25519", false, [
      "deriveBits",
    ])
    .then((own) => ({ privateKey: own, publicKey: new Uint8Array(raw) }));
}
