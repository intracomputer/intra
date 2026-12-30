// The browser's half of the handshake against the published vectors, and what a link is.
import assert from "node:assert/strict";
import { webcrypto } from "node:crypto";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { ask, frame, framesOf, prologue, proof, readLink, toBase64url } from "../line.js";

const vectors = JSON.parse(readFileSync(new URL("noise-ik.json", import.meta.url), "utf8"));
const bytes = (hex) => new Uint8Array(Buffer.from(hex, "hex"));
const hex = (b) => Buffer.from(b).toString("hex");

/** A key pair of a secret that is written down, which only a test has. */
async function pairOf(secret) {
  const pkcs8 = Buffer.concat([Buffer.from("302e020100300506032b656e04220420", "hex"), Buffer.from(secret, "hex")]);
  const privateKey = await webcrypto.subtle.importKey("pkcs8", pkcs8, "X25519", true, ["deriveBits"]);
  const { x } = await webcrypto.subtle.exportKey("jwk", privateKey);
  return { privateKey, publicKey: new Uint8Array(Buffer.from(x, "base64url")) };
}

test("the published vectors, byte for byte", async () => {
  assert.equal(vectors.length, 2);
  for (const it of vectors) {
    const own = await pairOf(it.init_static);
    const once = await pairOf(it.init_ephemeral);
    const { message, answered } = await ask(bytes(it.init_prologue), own, bytes(it.init_remote_static), bytes(it.messages[0].payload), once);
    assert.equal(hex(message), it.messages[0].ciphertext);
    const { out, back, hash, said } = await answered(bytes(it.messages[1].ciphertext));
    assert.equal(hex(said), it.messages[1].payload);
    if (it.handshake_hash) assert.equal(hex(hash), it.handshake_hash);
    for (const [i, { payload, ciphertext }] of it.messages.slice(2).entries()) {
      if (i % 2 === 0) assert.equal(hex(await out.seal(bytes(payload))), ciphertext);
      else assert.equal(hex(await back.open(bytes(ciphertext))), payload);
    }
  }
});

test("an answer that was changed anywhere is none, and the right one still is after it", async () => {
  const it = vectors[0];
  const { answered } = await ask(bytes(it.init_prologue), await pairOf(it.init_static), bytes(it.init_remote_static), bytes(it.messages[0].payload), await pairOf(it.init_ephemeral));
  const good = bytes(it.messages[1].ciphertext);
  for (let i = 0; i < good.length; i++) {
    const bad = good.slice();
    bad[i] ^= 1;
    await assert.rejects(answered(bad));
  }
  await assert.rejects(answered(good.slice(0, 40)));
  assert.equal(hex((await answered(good)).said), it.messages[1].payload);
});

test("what comes later is taken once and in order", async () => {
  const it = vectors[0];
  const { answered } = await ask(bytes(it.init_prologue), await pairOf(it.init_static), bytes(it.init_remote_static), bytes(it.messages[0].payload), await pairOf(it.init_ephemeral));
  const { back } = await answered(bytes(it.messages[1].ciphertext));
  const [first, second] = [bytes(it.messages[3].ciphertext), bytes(it.messages[5].ciphertext)];
  await assert.rejects(back.open(second));
  await back.open(first);
  await assert.rejects(back.open(first));
  await back.open(second);
});

test("a key that gives everybody the same secret is refused", async () => {
  const own = await pairOf(vectors[0].init_static);
  for (const low of ["00".repeat(32), `01${"00".repeat(31)}`, "e0eb7a7c3b41b8ae1656e3faf19fc46ada098deb9c32b1fd866205165f49b800", `ed${"ff".repeat(30)}7f`])
    await assert.rejects(ask(new Uint8Array(0), own, bytes(low)));
});

test("a link is read whole or not at all, and a proof is of all that it holds", async () => {
  const [hub, secret] = [new Uint8Array(32).fill(255), new Uint8Array(16).fill(7)];
  const text = `intra.line.v1.a-B_1.${toBase64url(hub)}.012345.${toBase64url(secret)}`;
  assert.deepEqual(readLink(text), { session: "a-B_1", hub, digits: "012345", secret });
  for (const bad of ["", text.slice(1), text.slice(0, -1), `${text}A`, text.replace("v1", "v2"), text.replace("012345", "01234")]) assert.throws(() => readLink(bad));
  const one = hex(await proof(secret, "012345", hub));
  assert.notEqual(one, hex(await proof(secret, "012346", hub)));
  assert.notEqual(one, hex(await proof(hub, "012345", hub)));
  assert.notEqual(one, hex(await proof(secret, "012345", secret)));
});

test("frames, and the prologue the hub makes too", () => {
  const all = [...framesOf(new Uint8Array([...frame(1, 7, Uint8Array.of(1, 2)), ...frame(3, 4_000_000_000)]))];
  assert.deepEqual(all.map(({ kind, call, bytes: b }) => [kind, call, [...b]]), [[1, 7, [1, 2]], [3, 4_000_000_000, []]]);
  assert.throws(() => [...framesOf(frame(1, 7, Uint8Array.of(1)).slice(0, -1))]);
  assert.equal(hex(prologue("s", "dd")), `0d${Buffer.from("intra.line.v1").toString("hex")}01730264` + "64");
});
