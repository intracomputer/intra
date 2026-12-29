import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";

const REPO = NodePath.resolve(import.meta.dirname, "..");
export const MARKER = ".test-engine";
const HIS_ROOTS = [".t3", ".intra", ".intra-backups", ".intra-staging"];
const KEPT_ENV = ["PATH", "SHELL", "TMPDIR", "LANG", "LC_ALL", "TERM", "USER", "LOGNAME", "TZ"];

export class TestEngineRefused extends Error {
  override readonly name = "TestEngineRefused";
}

export interface TestEngine {
  readonly base: string;
  readonly home: string;
  readonly env: Readonly<Record<string, string>>;
}

export interface TestEngineOptions {
  readonly env?: Readonly<Record<string, string | undefined>>;
  readonly development?: boolean;
}

const realHome = (): string => NodeOS.userInfo().homedir;

function realPathOf(path: string): string {
  const absolute = NodePath.resolve(path);
  if (NodeFS.existsSync(absolute)) return NodeFS.realpathSync(absolute);
  const parent = NodePath.dirname(absolute);
  return parent === absolute
    ? absolute
    : NodePath.join(realPathOf(parent), NodePath.basename(absolute));
}

export function guardBase(base: string): void {
  const real = realPathOf(base);
  for (const root of HIS_ROOTS) {
    const his = realPathOf(NodePath.join(realHome(), root));
    if (real === his || real.startsWith(`${his}${NodePath.sep}`)) {
      throw new TestEngineRefused(`refused: ${base} is under the owner's ~/${root}`);
    }
  }
  if (!NodeFS.existsSync(real)) return;
  if (NodeFS.readdirSync(real).length > 0 && !NodeFS.existsSync(NodePath.join(real, MARKER))) {
    throw new TestEngineRefused(
      `refused: ${base} has no ${MARKER} marker, so this helper did not make it`,
    );
  }
}

export function prepareTestEngine(base?: string, options: TestEngineOptions = {}): TestEngine {
  const dir =
    base === undefined
      ? NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "test-engine-"))
      : NodePath.resolve(base);
  guardBase(dir);
  NodeFS.mkdirSync(dir, { recursive: true });
  NodeFS.writeFileSync(NodePath.join(dir, MARKER), "");
  const home = NodePath.join(dir, "home");
  NodeFS.mkdirSync(home, { recursive: true });
  const development = NodePath.join(home, "Development");
  if (options.development === true && !NodeFS.existsSync(development)) {
    NodeFS.symlinkSync(NodePath.join(realHome(), "Development"), development);
  }

  const kept: Record<string, string> = {};
  for (const [name, value] of Object.entries(process.env))
    if (value !== undefined && (KEPT_ENV.includes(name) || name.startsWith("INTRA_")))
      kept[name] = value;
  return { base: dir, home, env: withEnv(kept, pinnedEnv(home), options.env) };
}

function withEnv(
  base: Readonly<Record<string, string>>,
  pinned: Readonly<Record<string, string>>,
  extra: Readonly<Record<string, string | undefined>> = {},
): Record<string, string> {
  const env = { ...base };
  for (const [name, value] of Object.entries(extra)) if (value !== undefined) env[name] = value;
  return Object.assign(env, pinned);
}

function pinnedEnv(home: string): Record<string, string> {
  const inHome = (path: string) => NodePath.join(home, path);
  return {
    HOME: home,
    XDG_CONFIG_HOME: inHome(".config"),
    XDG_DATA_HOME: inHome(".local/share"),
    XDG_STATE_HOME: inHome(".local/state"),
    XDG_CACHE_HOME: inHome(".cache"),
    CLAUDE_CONFIG_DIR: inHome(".claude"),
    CODEX_HOME: inHome(".codex"),
    INTRA_AGENTS_MOCK: "1",
  };
}

export function spawnTestEngine(
  engine: TestEngine,
  command: string,
  args: ReadonlyArray<string>,
  options: Omit<NodeChildProcess.SpawnOptions, "env"> & {
    readonly env?: Readonly<Record<string, string | undefined>>;
  } = {},
): NodeChildProcess.ChildProcess {
  guardBase(engine.base);
  const { env, ...rest } = options;
  return NodeChildProcess.spawn(command, [...args], {
    cwd: engine.base,
    ...rest,
    env: withEnv(engine.env, pinnedEnv(engine.home), env),
  });
}

export function seedAgents(pluginsDir: string): void {
  const dir = NodePath.join(pluginsDir, "agents");
  NodeFS.mkdirSync(dir, { recursive: true });
  NodeChildProcess.execFileSync(NodePath.join(REPO, "scripts/programs-build.sh"), {
    stdio: "ignore",
  });
  for (const name of ["plugin.json", "agents-program"])
    NodeFS.copyFileSync(NodePath.join(REPO, "plugins/agents", name), NodePath.join(dir, name));
}

const isMain =
  process.argv[1] !== undefined &&
  NodePath.resolve(process.argv[1]) === NodePath.resolve(import.meta.filename);

if (isMain) {
  const [command, base] = process.argv.slice(2);
  if (command !== "env" || base === undefined) {
    console.error("usage: node scripts/test-engine.ts env <base>");
    process.exit(2);
  }
  try {
    const engine = prepareTestEngine(base, {
      development: process.env.TEST_ENGINE_DEVELOPMENT === "1",
    });
    process.stdout.write(
      Object.entries(engine.env)
        .map(([name, value]) => `${name}=${value}\0`)
        .join(""),
    );
  } catch (error) {
    console.error(error instanceof Error ? error.message : String(error));
    process.exit(1);
  }
}
