// The whole road on this machine: the real hub, the real relay and accounts service in Miniflare, both behind TLS with a certificate
// of this run alone, and made-up chats by the scripted provider. scripts/line-road.sh builds what it starts.
import { execFileSync, spawn } from "node:child_process";
import {
  createHash,
  createPrivateKey,
  createPublicKey,
  generateKeyPairSync,
  sign,
} from "node:crypto";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync } from "node:fs";
import https from "node:https";
import net from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import readline from "node:readline";
import tls from "node:tls";
import { fileURLToPath } from "node:url";
import { accounts, addDevice, grantOf, relayKeys, signIn } from "../../../accounts/test/harness.js";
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

/** `vars`: the accounts service's, where a test's browser reaches it by an address of its own. */
export async function world(vars) {
  const dir = mkdtempSync(join(tmpdir(), "line-"));
  const made = certificate(dir);
  const service = await accounts(vars);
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
      const it = await visitor.request(`https://localhost:${webPort}${request.url}`, {
        method: request.method,
        body: body || undefined,
        headers,
        origin: undefined,
      });
      response.writeHead(it.status, { "content-type": "application/json" });
      response.end(it.json ? JSON.stringify(front.bend(request.url, it.json)) : it.text);
    });
  });
  // The relay over TLS, passed on byte for byte. A door can be cut, or go still as a network that went without a word.
  const doorTo = () => {
    const sockets = new Map();
    let still = false;
    const server = tls.createServer({ ...made, minVersion: "TLSv1.3" }, (outer) => {
      const inner = net.connect(Number(passing.url.port), passing.url.hostname);
      for (const [one, other] of [
        [outer, inner],
        [inner, outer],
      ]) {
        sockets.set(one, other);
        if (!still) one.pipe(other);
        one.on("error", () => other.destroy());
        one.on("close", () => (sockets.delete(one), other.destroy()));
      }
    });
    return {
      server,
      cut: () => [...sockets.keys()].forEach((one) => one.destroy()),
      hold: (now) => {
        still = now;
        for (const [one, other] of sockets) {
          if (now) {
            one.unpipe(other);
            one.pause();
          } else one.pipe(other);
        }
      },
    };
  };
  const door = doorTo();
  /** Those of the other computers, each its own, so that one's network can go alone. */
  const doors = [];
  // One that shows a certificate nobody here signed.
  mkdirSync(join(dir, "other"));
  const stray = tls.createServer(certificate(join(dir, "other")), (socket) =>
    socket.on("error", () => {}),
  );
  const listen = (server) =>
    new Promise((done) => server.listen(0, "localhost", () => done(server.address().port)));
  const [webPort, doorPort, strayPort] = [
    await listen(web),
    await listen(door.server),
    await listen(stray),
  ];

  const plugins = join(dir, "plugins");
  mkdirSync(plugins);
  for (const id of ["agents", "code", "files", "git", "tasks", "terminal", "theme"])
    symlinkSync(join(repo, "plugins", id), join(plugins, id));
  const root = join(dir, "root");
  const hub = await startHub({
    root,
    plugins,
    ca: made.ca,
    trust: `localhost ${made.der}`,
    computer: "Mac",
  });

  const { browser } = await signIn(service, "ada");
  const it = {
    service,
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
    cut: () => door.cut(),
    /** A device of the same person, with a credential of its own. `pair`: the key it signs in with. */
    device: (name = "Phone", pair) => addDevice(service, browser, name, pair),
    /** A device of somebody else's. */
    stranger: async () => addDevice(service, (await signIn(service, "eve")).browser, "Theirs"),
    restart: async () => {
      await it.hub.stop();
      it.hub = await startHub({
        root,
        plugins,
        ca: made.ca,
        trust: `localhost ${made.der}`,
        computer: "Mac",
      });
    },
    /** The person turns the line on, and lets the hub in at the service's page. */
    turnOn: () => turnOn(it.hub),
    /** Another computer of the same person: a hub with a root of its own, on their account. */
    second: async (computer) => {
      const hub = await startHub({
        root: join(dir, computer.replaceAll(" ", "-")),
        plugins,
        ca: made.ca,
        trust: `localhost ${made.der}`,
        computer,
      });
      const own = doorTo();
      doors.push(own);
      await turnOn(hub, `wss://localhost:${await listen(own.server)}`);
      /** Its network goes, and nothing says so: what it sends and is sent stays where it is. */
      hub.offline = own.hold;
      return hub;
    },
    /** The person removes the computer from their account, and it hears so the next time it turns the line on. */
    remove: async () => {
      const { device } = JSON.parse(readFileSync(join(root, "remote/line.json"), "utf8"));
      const gone = await browser.request(`/v1/devices/${device}`, { method: "DELETE" });
      if (gone.status !== 200) throw new Error(gone.text);
      await it.hub.person("phone.line", { on: false });
      await it.hub.person("phone.line", { on: true });
      await until("the word that it was removed", async () =>
        (await it.hub.person("phone.get")).line.state === "stopped" ? true : null,
      );
    },
    /** Its session and public key, as the accounts service tells them to a page of the person's. */
    computer: () => {
      const secret = readFileSync(join(root, "remote/line-key"));
      const der = Buffer.concat([Buffer.from("302e020100300506032b656e04220420", "hex"), secret]);
      const own = createPublicKey(createPrivateKey({ key: der, format: "der", type: "pkcs8" }));
      const { session } = JSON.parse(readFileSync(join(root, "remote/line.json"), "utf8"));
      return {
        session,
        hub: new Uint8Array(Buffer.from(own.export({ format: "jwk" }).x, "base64url")),
      };
    },
    /** What the accounts service says of `key`, the public key of a page that signed in as `dev` (accounts/src/grant.ts). */
    grant: (dev, key, until, session = it.computer().session) =>
      grantOf(service.grantsOf(session), dev, Buffer.from(key).toString("base64url"), until),
    up: () =>
      until("line", async () =>
        (await it.hub.person("phone.get")).line.state === "on" ? true : null,
      ),
    stop: async () => {
      await it.hub.stop();
      it.cut();
      web.close();
      web.closeAllConnections();
      for (const one of [door, ...doors]) {
        one.cut();
        one.server.close();
      }
      stray.close();
      await Promise.all([service.stop(), passing.stop()]);
      rmSync(dir, { recursive: true, force: true });
    },
  };
  return it;

  async function turnOn(hub, relayAt = it.secureRelayUrl) {
    await hub.person("phone.line", {
      on: true,
      accounts: it.accountsUrl,
      relay: relayAt,
    });
    const { line } = await until("code", async () => {
      const now = await hub.person("phone.get");
      return now.line.state === "signing-in" && now.line.code ? now : null;
    });
    await browser.request(`/device?user_code=${line.code}`);
    const approved = await browser.request("/api/auth/device/approve", {
      method: "POST",
      body: { userCode: line.code },
    });
    if (approved.status !== 200) throw new Error(approved.text);
    return until("line", async () =>
      (await hub.person("phone.get")).line.state === "on" ? true : null,
    );
  }
}

async function startHub({ root, plugins, ca, trust, computer }) {
  const program = process.env.INTRA_TEST_HUB;
  if (!program) throw new Error("INTRA_TEST_HUB names no hub: scripts/line-road.sh");
  // No proxy between it and this machine. `INTRA_TEST_TRUST` is for the Mac, which reads no certificate file.
  const env = {
    PATH: process.env.PATH,
    HOME: join(root, "home"),
    SSL_CERT_FILE: ca,
    INTRA_TEST_TRUST: trust,
    no_proxy: "localhost",
    // For scripts/windows/far-hub.mjs, whose hub is on another machine.
    ...(process.env.WINDOWS_SSH && { WINDOWS_SSH: process.env.WINDOWS_SSH, LINE_LOG: "1" }),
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
    Computer: computer,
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
    root,
    pid: child.pid,
    /** What a test asks of the running hub's insides (hub/blood/test-hub/control.blood). */
    control: async (op) => {
      child.stdin.write(`${JSON.stringify(op)}\n`);
      return JSON.parse((await said.next()).value);
    },
    /** Its process stands still, or goes on. One on another machine is told so by what started it there. */
    hold: async (still) => {
      if (!env.WINDOWS_SSH) return process.kill(child.pid, still ? "SIGSTOP" : "SIGCONT");
      child.stdin.write(`${JSON.stringify({ hold: still })}\n`);
      await said.next();
    },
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
