import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import { afterEach, describe, expect, it } from "vite-plus/test";

const HELPER = NodePath.join(import.meta.dirname, "share-guard.sh");
const made: string[] = [];
afterEach(() => {
  for (const dir of made.splice(0)) NodeFS.rmSync(dir, { recursive: true, force: true });
});

const scratch = (): string => {
  const dir = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "share-guard-test-"));
  made.push(dir);
  return dir;
};

const BUILT_INTRA = "built-intra";
const STALE_INTRA = "stale-re-signed-intra";
const MACHO = Buffer.from([0xcf, 0xfa, 0xed, 0xfe]);
const BUILT_RUN = Buffer.concat([MACHO, Buffer.from("built-run")]);
const STALE_RUN = Buffer.concat([MACHO, Buffer.from("stale-run")]);

const fakeDelivery = () => {
  const root = scratch();
  const served = NodePath.join(root, "plugins", "current");
  const building = NodePath.join(root, "plugins", ".1.building");
  NodeFS.mkdirSync(NodePath.join(served, "plugins", "p"), { recursive: true });
  NodeFS.mkdirSync(NodePath.join(building, "plugins", "p"), { recursive: true });
  const write = (dir: string, name: string, body: string | Buffer, mode: number) =>
    NodeFS.writeFileSync(NodePath.join(dir, name), body, { mode });
  write(served, "intra", STALE_INTRA, 0o755);
  write(served, "hub", "#!/bin/sh\n", 0o755);
  write(NodePath.join(served, "plugins", "p"), "run", STALE_RUN, 0o644);
  write(building, "intra", BUILT_INTRA, 0o755);
  write(building, "hub", "built-hub", 0o755);
  write(NodePath.join(building, "plugins", "p"), "run", BUILT_RUN, 0o644);
  write(building, "data.txt", "built-data", 0o644);
  const hub = NodePath.join(served, "hub");
  NodeFS.writeFileSync(
    hub,
    '#!/bin/sh\nrm -f "$3/intra" "$3/plugins/p/run"\nln "$2/intra" "$3/intra"\nln "$2/plugins/p/run" "$3/plugins/p/run"\n',
    { mode: 0o755 },
  );
  return { served, building };
};

const runGuard = (served: string, building: string) =>
  NodeChildProcess.spawnSync(HELPER, [served, building], {
    encoding: "utf8",
    env: { ...process.env, INTRA_BG: "1" },
  });

describe("share-guard: a delivery keeps the runnable files it built", () => {
  it("puts the built program and Mach-O back after an old hub shares stale ones over them", () => {
    const { served, building } = fakeDelivery();
    const result = runGuard(served, building);
    expect(result.status, result.stderr).toBe(0);
    const intra = NodePath.join(building, "intra");
    expect(NodeFS.readFileSync(intra, "utf8")).toBe(BUILT_INTRA);
    expect(NodeFS.statSync(intra).ino).not.toBe(
      NodeFS.statSync(NodePath.join(served, "intra")).ino,
    );
    expect(NodeFS.statSync(intra).mode & 0o111).toBe(0o755 & 0o111);
    const run = NodePath.join(building, "plugins", "p", "run");
    expect(NodeFS.readFileSync(run)).toEqual(BUILT_RUN);
    expect(NodeFS.readFileSync(NodePath.join(building, "hub"), "utf8")).toBe("built-hub");
    expect(NodeFS.readFileSync(NodePath.join(building, "data.txt"), "utf8")).toBe("built-data");
    expect(NodeFS.readFileSync(NodePath.join(served, "intra"), "utf8")).toBe(STALE_INTRA);
    expect(NodeFS.readFileSync(NodePath.join(served, "plugins", "p", "run"))).toEqual(STALE_RUN);
  });
});
