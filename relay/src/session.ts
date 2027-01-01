import { DurableObject } from "cloudflare:workers";
import type { Env } from "./index";
import {
  Bucket,
  CLIENTS,
  CLOSE,
  COUNTED_BYTES,
  FRAME_BYTES,
  LEAST_BYTES,
  PROTOCOL,
  QUEUE_BYTES,
  QUEUE_FRAMES,
  UNSENT_BYTES,
} from "./limits";
import { type Claims, ID, verify } from "./token";

/** What a socket keeps through hibernation. */
interface Peer {
  claims: Claims;
  since: number; // when it connected
  gone: boolean; // closed by us or by the other end; nothing more goes in or out
}

interface Queued extends Record<string, SqlStorageValue> {
  id: number;
  dev: string;
  ref: number;
  body: ArrayBuffer;
}

const peer = (ws: WebSocket): Peer => ws.deserializeAttachment();
const now = () => Date.now();
const today = () => Math.floor(now() / 86_400_000);

/**
 * One session: at most one host, up to 32 clients. It passes frames and reads none of them.
 * Everything that must outlive hibernation is in storage or in the sockets' attachments.
 */
export class Session extends DurableObject<Env> {
  private readonly sql: SqlStorage;
  private readonly buckets = new WeakMap<WebSocket, Bucket>();
  private readonly everyone: Bucket;
  /** What came in on `day`, and how much of it is written down. */
  private passed: { day: number; bytes: number };
  private counted: number;

  constructor(ctx: DurableObjectState, env: Env) {
    super(ctx, env);
    this.sql = ctx.storage.sql;
    this.sql.exec(`
      CREATE TABLE IF NOT EXISTS queue (id INTEGER PRIMARY KEY, dev TEXT, ref INTEGER, expires INTEGER, body BLOB);
      CREATE TABLE IF NOT EXISTS missed (id INTEGER PRIMARY KEY, dev TEXT, ref INTEGER);
    `);
    this.everyone = new Bucket(
      Number(env.SESSION_MESSAGES_PER_SECOND),
      Number(env.SESSION_BYTES_PER_SECOND),
    );
    this.passed = ctx.storage.kv.get("passed") ?? { day: today(), bytes: 0 };
    this.counted = this.passed.bytes;
    ctx.setWebSocketAutoResponse(new WebSocketRequestResponsePair("ping", "pong"));
  }

  /** Only the Worker reaches this, with claims it has verified. */
  async fetch(request: Request): Promise<Response> {
    const claims: Claims = JSON.parse(request.headers.get("x-claims")!);
    this.endExpired();
    const [theirs, ours] = Object.values(new WebSocketPair()) as [WebSocket, WebSocket];
    const answer = new Response(null, {
      status: 101,
      webSocket: theirs,
      headers: { "Sec-WebSocket-Protocol": PROTOCOL },
    });

    const refusal = this.refusal(claims);
    if (refusal) {
      ours.accept();
      ours.close(...refusal);
      return answer;
    }

    // A device has one connection per role: a new one ends the old, silently for the others.
    if (claims.role === "host") {
      const old = this.host();
      if (old)
        this.end(
          old,
          peer(old).claims.epoch < claims.epoch ? CLOSE.newLease : CLOSE.replaced,
          "replaced",
          true,
        );
      this.ctx.storage.kv.put("lease", { epoch: claims.epoch, dev: claims.dev, sub: claims.sub });
    } else {
      for (const old of this.client(claims.dev)) this.end(old, CLOSE.replaced, "replaced", true);
    }

    const tags = claims.role === "host" ? ["host"] : ["client", `client:${claims.dev}`];
    this.ctx.acceptWebSocket(ours, tags);
    ours.serializeAttachment({ claims, since: now(), gone: false } satisfies Peer);

    if (claims.role === "host") {
      this.tell(ours, { t: "welcome", clients: this.clients().map((c) => peer(c).claims.dev) });
      for (const c of this.clients()) this.tell(c, { t: "host", here: true, epoch: claims.epoch });
      await this.flush(ours);
    } else {
      const host = this.host();
      this.tell(ours, {
        t: "welcome",
        host: host ? { here: true, epoch: peer(host).claims.epoch } : { here: false },
      });
      if (host) this.tell(host, { t: "client", id: claims.dev, here: true });
      const missed = this.sql
        .exec<{ ref: number }>("DELETE FROM missed WHERE dev = ? RETURNING ref", claims.dev)
        .toArray();
      if (missed.length)
        this.tell(ours, { t: "dropped", refs: missed.map((m) => m.ref), reason: "expired" });
    }
    return answer;
  }

  /** Whether the session has had its share of today, with `size` more. */
  private isSpent(size: number): boolean {
    if (this.passed.day !== today()) {
      this.passed = { day: today(), bytes: 0 };
      this.counted = 0;
    }
    this.passed.bytes += size;
    const spent = this.passed.bytes > Number(this.env.SESSION_BYTES_PER_DAY);
    if (this.passed.bytes - this.counted >= COUNTED_BYTES || (spent && size > 0)) {
      this.ctx.storage.kv.put("passed", this.passed);
      this.counted = this.passed.bytes;
    }
    return spent;
  }

  private refusal(claims: Claims): [number, string] | undefined {
    if (this.isSpent(0)) return [CLOSE.spent, "today's limit"];
    if (claims.role === "host") {
      const lease = this.lease();
      // A session stays with the account that first hosted it, whatever a token says. Its clients may be of other accounts: a team.
      if (lease && lease.sub !== claims.sub) return [CLOSE.token, "another account's session"];
      if (
        lease &&
        (claims.epoch < lease.epoch || (claims.epoch === lease.epoch && claims.dev !== lease.dev))
      )
        return [CLOSE.staleLease, "stale lease"];
    } else if (this.clients().filter((c) => peer(c).claims.dev !== claims.dev).length >= CLIENTS) {
      return [CLOSE.full, "session full"];
    }
    return undefined;
  }

  async webSocketMessage(ws: WebSocket, message: string | ArrayBuffer): Promise<void> {
    this.endExpired();
    const { claims, gone } = peer(ws);
    if (gone) return;

    const size =
      typeof message === "string"
        ? new TextEncoder().encode(message).byteLength
        : message.byteLength;
    if (size > FRAME_BYTES) return this.end(ws, CLOSE.tooBig, "frame too big");
    let own = this.buckets.get(ws);
    if (!own) {
      own = new Bucket(
        Number(this.env.CONNECTION_MESSAGES_PER_SECOND),
        Number(this.env.CONNECTION_BYTES_PER_SECOND),
      );
      this.buckets.set(ws, own);
    }
    // The host's messages count for the session, but clients cannot use up its allowance and get it closed.
    const sessionOk = this.everyone.take(size);
    if (!own.take(size) || (!sessionOk && claims.role === "client"))
      return this.end(ws, CLOSE.rate, "too fast");

    if (this.isSpent(Math.max(size, LEAST_BYTES))) {
      for (const one of [...this.clients(), ws, this.host()])
        if (one) this.end(one, CLOSE.spent, "today's limit");
      return;
    }

    if (typeof message === "string") return this.refresh(ws, message);
    if (claims.role === "host") this.fromHost(ws, new Uint8Array(message));
    else await this.fromClient(ws, claims.dev, new Uint8Array(message));
  }

  webSocketClose(ws: WebSocket): void {
    if (!peer(ws)?.gone) this.end(ws, 1000, "bye");
  }

  webSocketError(ws: WebSocket): void {
    this.webSocketClose(ws);
  }

  /** The only alarm: queued frames that have waited long enough. */
  async alarm(): Promise<void> {
    this.endExpired();
    await this.expire();
  }

  // host → clients: [length of id][id][body]; length 0 is every client.
  private fromHost(ws: WebSocket, frame: Uint8Array): void {
    const length = frame[0];
    if (length === undefined || frame.length < 1 + length)
      return this.end(ws, CLOSE.protocol, "bad frame");
    const id = new TextDecoder().decode(frame.subarray(1, 1 + length));
    // A tag has a longest length, so an id is checked before it is looked up.
    if (length && !ID.test(id)) return this.end(ws, CLOSE.protocol, "bad frame");
    const body = frame.subarray(1 + length);
    for (const c of length ? this.client(id) : this.clients()) this.send(c, body);
  }

  // client → host: [ref, 4 bytes][body] becomes [length of id][id][body].
  private async fromClient(ws: WebSocket, dev: string, frame: Uint8Array): Promise<void> {
    if (frame.length < 4) return this.end(ws, CLOSE.protocol, "bad frame");
    const ref = new DataView(frame.buffer, frame.byteOffset).getUint32(0);
    const body = frame.subarray(4);
    const host = this.host();
    if (host && this.send(host, addressed(dev, body))) return;

    const { frames, bytes } = this.sql
      .exec<{ frames: number; bytes: number }>(
        "SELECT COUNT(*) AS frames, COALESCE(SUM(LENGTH(body)), 0) AS bytes FROM queue",
      )
      .one();
    if (frames >= QUEUE_FRAMES || bytes + body.length > QUEUE_BYTES)
      return void this.tell(ws, { t: "dropped", refs: [ref], reason: "full" });
    const expires = now() + Number(this.env.QUEUE_SECONDS) * 1000;
    this.sql.exec(
      "INSERT INTO queue (dev, ref, expires, body) VALUES (?, ?, ?, ?)",
      dev,
      ref,
      expires,
      body.slice().buffer,
    );
    this.tell(ws, { t: "queued", ref });
    if ((await this.ctx.storage.getAlarm()) === null) await this.ctx.storage.setAlarm(expires);
  }

  /** Gives a new host what waited for it. Deleted before it leaves: at most once. */
  private async flush(host: WebSocket): Promise<void> {
    await this.expire();
    const waiting = this.sql
      .exec<Queued>("SELECT id, dev, ref, body FROM queue ORDER BY id")
      .toArray();
    for (const q of waiting) {
      if (peer(host).gone) return;
      this.sql.exec("DELETE FROM queue WHERE id = ?", q.id);
      this.send(host, addressed(q.dev, new Uint8Array(q.body)));
    }
    if (waiting.length) await this.ctx.storage.deleteAlarm();
  }

  /** Drops what is too old, tells who sent it (now or when they are back), and sets the next alarm. */
  private async expire(): Promise<void> {
    const old = this.sql
      .exec<{ dev: string; ref: number }>(
        "DELETE FROM queue WHERE expires <= ? RETURNING dev, ref",
        now(),
      )
      .toArray();
    for (const [dev, rows] of Map.groupBy(old, (row) => row.dev)) {
      const refs = rows.map((row) => row.ref);
      const [there] = this.client(dev);
      if (there && this.tell(there, { t: "dropped", refs, reason: "expired" })) continue;
      for (const ref of refs)
        this.sql.exec("INSERT INTO missed (dev, ref) VALUES (?, ?)", dev, ref);
    }
    if (old.length)
      this.sql.exec(
        "DELETE FROM missed WHERE id NOT IN (SELECT id FROM missed ORDER BY id DESC LIMIT ?)",
        QUEUE_FRAMES,
      );
    const { next } = this.sql
      .exec<{ next: number | null }>("SELECT MIN(expires) AS next FROM queue")
      .one();
    if (next !== null) await this.ctx.storage.setAlarm(next);
  }

  /** A fresh token on an open connection: {"t":"token","token":"..."}. */
  private async refresh(ws: WebSocket, message: string): Promise<void> {
    // Held, so that frames sent after the token are handled after it.
    await this.ctx.blockConcurrencyWhile(async () => {
      let token: unknown;
      try {
        const m = JSON.parse(message);
        if (m.t === "token") token = m.token;
      } catch {}
      if (typeof token !== "string") return this.end(ws, CLOSE.protocol, "bad message");

      const fresh = await verify(token, this.env.KEYS);
      const { claims, since, gone } = peer(ws);
      if (gone) return;
      const same = (k: "sub" | "dev" | "role" | "sid") =>
        typeof fresh !== "string" && fresh[k] === claims[k];
      if (typeof fresh === "string" || !(same("sub") && same("dev") && same("role") && same("sid")))
        return this.end(ws, CLOSE.token, "bad token");
      if (fresh.epoch < claims.epoch) return this.end(ws, CLOSE.staleLease, "stale lease");

      ws.serializeAttachment({ claims: fresh, since, gone: false } satisfies Peer);
      if (fresh.epoch > claims.epoch) {
        this.ctx.storage.kv.put("lease", { epoch: fresh.epoch, dev: fresh.dev, sub: fresh.sub });
        for (const c of this.clients()) this.tell(c, { t: "host", here: true, epoch: fresh.epoch });
      }
      this.tell(ws, { t: "token", exp: fresh.exp });
    });
  }

  /**
   * Closes every connection whose token has run out, and a host that has stopped pinging: its network went without
   * a word, and what is sent to it would be lost. There is no timer for it (a timer would keep the object awake):
   * it happens before anything else is done, so an expired socket gets and gives nothing.
   */
  private endExpired(): void {
    for (const ws of this.open())
      if (peer(ws).claims.exp * 1000 <= now()) this.end(ws, CLOSE.token, "token expired");
    const host = this.host();
    if (!host) return;
    // The runtime answers a ping without waking us, and keeps when.
    const heard = Math.max(
      peer(host).since,
      this.ctx.getWebSocketAutoResponseTimestamp(host)?.getTime() ?? 0,
    );
    if (now() - heard > Number(this.env.HOST_SILENCE_SECONDS) * 1000)
      this.end(host, CLOSE.silent, "silent");
  }

  private end(ws: WebSocket, code: number, reason: string, quietly = false): void {
    const { claims, since, gone } = peer(ws);
    if (gone) return;
    ws.serializeAttachment({ claims, since, gone: true } satisfies Peer);
    try {
      ws.close(code, reason);
    } catch {}
    if (quietly) return;
    if (claims.role === "host") {
      for (const c of this.clients()) this.tell(c, { t: "host", here: false });
    } else {
      const host = this.host();
      if (host) this.tell(host, { t: "client", id: claims.dev, here: false });
    }
  }

  /** False when it did not go: the socket is gone, or too slow and now closed. */
  private send(ws: WebSocket, data: string | Uint8Array): boolean {
    if (peer(ws).gone) return false;
    if ((ws.bufferedAmount ?? 0) + data.length > UNSENT_BYTES) {
      this.end(ws, CLOSE.slow, "reading too slowly");
      return false;
    }
    try {
      ws.send(data);
      return true;
    } catch {
      return false;
    }
  }

  private tell(ws: WebSocket, message: object): boolean {
    return this.send(ws, JSON.stringify(message));
  }

  private lease(): { epoch: number; dev: string; sub: string } | undefined {
    return this.ctx.storage.kv.get("lease");
  }

  private open(tag?: string): WebSocket[] {
    return this.ctx.getWebSockets(tag).filter((ws) => !peer(ws).gone);
  }

  private host(): WebSocket | undefined {
    return this.open("host")[0];
  }

  private clients(): WebSocket[] {
    return this.open("client");
  }

  private client(dev: string): WebSocket[] {
    return this.open(`client:${dev}`);
  }
}

function addressed(dev: string, body: Uint8Array): Uint8Array {
  const frame = new Uint8Array(1 + dev.length + body.length);
  frame[0] = dev.length;
  new TextEncoder().encodeInto(dev, frame.subarray(1));
  frame.set(body, 1 + dev.length);
  return frame;
}
