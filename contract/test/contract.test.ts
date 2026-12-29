import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import { describe, expect, it } from "vite-plus/test";
import { CONTRACT_DIR, routeSetDirs } from "../src/gen/index.ts";
import { loadRouteSetDir } from "../src/load.ts";

const BIN = NodePath.join(CONTRACT_DIR, "src", "bin.ts");
const contract = (...args: string[]) => {
  const run = NodeChildProcess.spawnSync(process.execPath, [BIN, ...args], { encoding: "utf8" });
  return { status: run.status, out: `${run.stdout}${run.stderr}` };
};

const providersDir = NodePath.join(CONTRACT_DIR, "routes", "providers");
const raw = (): Record<string, any> =>
  JSON.parse(JSON.stringify(loadRouteSetDir(providersDir))) as Record<string, any>;

const routeNamed = (set: Record<string, any>, name: string): Record<string, any> =>
  set.routes.find((route: Record<string, any>) => route.name === name);

const broken: Record<string, (set: Record<string, any>) => void> = {
  "no-route-description": (set) => delete routeNamed(set, "threads.start").description,
  "no-property-description": (set) => {
    delete routeNamed(set, "threads.send").input.properties.text.description;
    delete set.types.Thread.properties.title.description;
  },
  "list-without-snapshot": (set) => delete routeNamed(set, "threads.list").events.snapshot,
  "example-off-schema": (set) => (routeNamed(set, "threads.send").example.output = { runId: 2 }),
  "error-without-description": (set) => {
    delete routeNamed(set, "threads.send").errors;
    routeNamed(set, "threads.send").errors = {
      invalid: { type: "object", properties: {}, required: [] },
    };
  },
};
const checked = (() => {
  const dir = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "contract-check-"));
  try {
    const files = Object.entries(broken).map(([name, breakIt]) => {
      const set = raw();
      breakIt(set);
      const file = NodePath.join(dir, `${name}.json`);
      NodeFS.writeFileSync(file, JSON.stringify(set));
      return file;
    });
    return contract("check", ...files);
  } finally {
    NodeFS.rmSync(dir, { recursive: true, force: true });
  }
})();

describe("route sets", () => {
  it("every set checks, and the generated outputs are current", () => {
    const ok = contract("check", ...routeSetDirs());
    expect(ok.out).not.toMatch(/missing|expected/);
    expect(ok.status).toBe(0);
    expect(contract("gen").status).toBe(0);
    const gen = contract("gen", "--check");
    expect(gen.out).not.toContain("stale");
    expect(gen.status).toBe(0);
  });

  it("refuse a malformed route file naming the file", () => {
    const dir = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "contract-bad-route-"));
    try {
      const setDir = NodePath.join(dir, "probe");
      NodeFS.mkdirSync(setDir);
      NodeFS.writeFileSync(
        NodePath.join(setDir, "set.json"),
        JSON.stringify({ set: "probe", description: "A probe set.", types: {} }),
      );
      const bad = NodePath.join(setDir, "probe.broken.json");
      NodeFS.writeFileSync(bad, "{ not json");
      const result = contract("check", setDir);
      expect(result.status).toBe(1);
      expect(result.out).toContain(bad);
    } finally {
      NodeFS.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("derive the set version from its files instead of a hand-bumped literal", () => {
    const dir = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "contract-derived-"));
    try {
      const setDir = NodePath.join(dir, "probe");
      NodeFS.mkdirSync(setDir);
      NodeFS.writeFileSync(
        NodePath.join(setDir, "set.json"),
        JSON.stringify({ set: "probe", description: "A probe set.", types: {} }),
      );
      const route = (name: string) => ({
        name,
        description: "Does a probe thing.",
        access: "read",
        agents: true,
        permission: "probe.read",
        budgetMs: 100,
        input: { description: "Nothing.", type: "object", properties: {}, required: [] },
        output: { description: "Nothing.", type: "object", properties: {}, required: [] },
        example: { input: {}, output: {} },
      });
      NodeFS.writeFileSync(
        NodePath.join(setDir, "probe.one.json"),
        JSON.stringify(route("probe.one")),
      );
      const v1 = loadRouteSetDir(setDir).version;
      expect(v1).toMatch(/^0\.\d+\.0$/);
      NodeFS.writeFileSync(
        NodePath.join(setDir, "probe.two.json"),
        JSON.stringify(route("probe.two")),
      );
      const v2 = loadRouteSetDir(setDir).version;
      expect(v2).toMatch(/^0\.\d+\.0$/);
      expect(v2).not.toBe(v1);
      NodeFS.writeFileSync(
        NodePath.join(setDir, "set.json"),
        JSON.stringify({ set: "probe", version: "9.9.9", description: "A probe set.", types: {} }),
      );
      const refused = contract("check", setDir);
      expect(refused.status).toBe(1);
      expect(refused.out).toContain("set.json");
      expect(refused.out).toContain("derived");
    } finally {
      NodeFS.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("refuse a broken set with a non-zero exit", () => {
    expect(checked.status).toBe(1);
    expect(checked.out).not.toMatch(/^ok /m);
  });

  it("refuse a route without a description", () => {
    expect(checked.out).toContain("threads.start: missing description");
  });

  it("refuse an input or output property without a description", () => {
    expect(checked.out).toContain("types.Thread.title: missing description");
    expect(checked.out).toContain("threads.send.input.text: missing description");
  });

  it("refuse a list route whose first event is not the snapshot", () => {
    expect(checked.out).toContain(
      'threads.list.events: a list route streams "snapshot" with the output\'s shape first',
    );
  });

  it("refuse an example that does not match its schema", () => {
    expect(checked.out).toContain(
      "threads.send.example.output: runId: expected string, got number",
    );
  });

  it("refuse a route error without a description", () => {
    expect(checked.out).toContain("threads.send.errors.invalid: missing description");
  });
});
