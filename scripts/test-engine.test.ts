import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import { afterEach, describe, expect, it } from "vite-plus/test";

import { MARKER, prepareTestEngine } from "./test-engine.ts";

const SH = NodePath.join(import.meta.dirname, "test-engine.sh");
const made: string[] = [];
afterEach(() => {
  for (const dir of made.splice(0)) NodeFS.rmSync(dir, { recursive: true, force: true });
});

const scratch = (): string => {
  const dir = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "test-engine-test-"));
  made.push(dir);
  return dir;
};

const throughWrapper = (base: string) => {
  const ran = NodePath.join(scratch(), "ran");
  const result = NodeChildProcess.spawnSync(SH, [base, "/bin/sh", "-c", 'env > "$0"', ran], {
    encoding: "utf8",
  });
  return { code: result.status, stderr: result.stderr, ran };
};

describe("test engine refusals happen before any process starts", () => {
  it("refuses a base under the owner's ~/.t3, and makes nothing there", () => {
    const his = NodePath.join(NodeOS.userInfo().homedir, ".t3", `never-made-${process.pid}`);
    expect(() => prepareTestEngine(his)).toThrow(/under the owner's ~\/\.t3/u);
    const wrapped = throughWrapper(his);
    expect(wrapped.code).toBe(1);
    expect(wrapped.stderr).toMatch(/under the owner's ~\/\.t3/u);
    expect(NodeFS.existsSync(wrapped.ran)).toBe(false);
    expect(NodeFS.existsSync(his)).toBe(false);
  });

  it("refuses a folder it did not make (no marker)", () => {
    const base = scratch();
    NodeFS.writeFileSync(NodePath.join(base, "someone-else"), "");
    expect(() => prepareTestEngine(base)).toThrow(new RegExp(`no ${MARKER} marker`, "u"));
    const wrapped = throughWrapper(base);
    expect(wrapped.code).toBe(1);
    expect(NodeFS.existsSync(wrapped.ran)).toBe(false);
  });
});

describe("a normal engine passes through the helper", () => {
  it("runs on a throwaway HOME, provider folders inside it", () => {
    const base = NodePath.join(scratch(), "engine");
    const wrapped = throughWrapper(base);
    expect(wrapped.code).toBe(0);
    const env = Object.fromEntries(
      NodeFS.readFileSync(wrapped.ran, "utf8")
        .trim()
        .split("\n")
        .map((line) => [line.slice(0, line.indexOf("=")), line.slice(line.indexOf("=") + 1)]),
    );
    const home = NodePath.join(base, "home");
    expect(env.HOME).toBe(home);
    for (const name of ["CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME"])
      expect(env[name]?.startsWith(`${home}/`)).toBe(true);
    expect(env.INTRA_AGENTS_MOCK).toBe("1");
    expect(env.ANTHROPIC_API_KEY).toBeUndefined();
  });
});
