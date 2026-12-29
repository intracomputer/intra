import * as NodePath from "node:path";
import type { Route, RouteSet } from "./format.ts";
import { ROUTES_DIR } from "./gen/index.ts";
import { loadRouteSetDir } from "./load.ts";
import { validate } from "./validate.ts";
import { callRoute, RPC_ERRORS, type CallOptions, type CallResult } from "./wire.ts";

export interface ConformanceReport {
  readonly passed: boolean;
  readonly lines: readonly string[];
}

const REPLY_TIMEOUT_MS = 60_000;

type Json = Record<string, unknown>;

const isObject = (value: unknown): value is Json =>
  typeof value === "object" && value !== null && !Array.isArray(value);

export const judgeCall = (
  set: RouteSet,
  route: Route,
  call: CallResult,
  expectStream: boolean,
): string[] => {
  const problems: string[] = [];
  for (const line of call.malformed) problems.push(`not a JSON-RPC message: ${line}`);
  if (call.error !== undefined) {
    problems.push(`error ${call.error.code}: ${call.error.message}`);
    return problems;
  }
  if (!call.stopped && call.result === undefined) problems.push("ended without an answer");
  if (call.result !== undefined)
    for (const problem of validate(route.output, call.result, set.types, "output"))
      problems.push(problem);
  if (!expectStream && call.events.length > 0)
    problems.push(`streamed ${call.events.length} events without watch`);
  if (expectStream) {
    if (call.events.length === 0) problems.push("streamed no events");
    else if (route.list === true && call.events[0]!.event !== "snapshot")
      problems.push(`first event was "${call.events[0]!.event}", expected "snapshot"`);
  }
  let sequence = -Infinity;
  let snapshots = 0;
  for (const [index, item] of call.events.entries()) {
    const spec = route.events?.[item.event];
    if (spec === undefined) {
      problems.push(
        `event ${index} "${item.event}" is not one of ${Object.keys(route.events ?? {}).join(", ")}`,
      );
      continue;
    }
    for (const problem of validate(spec.data, item.data, set.types, `${item.event}.data`))
      problems.push(problem);
    if (route.list === true && isObject(item.data) && typeof item.data.sequence === "number") {
      if (item.event === "snapshot" && ++snapshots > 1)
        problems.push(`event ${index}: a second snapshot`);
      if (item.data.sequence <= sequence)
        problems.push(
          `event ${index} "${item.event}": sequence ${item.data.sequence} after ${sequence}`,
        );
      sequence = item.data.sequence;
    }
  }
  if (call.firstMs > route.budgetMs)
    problems.push(`took ${Math.round(call.firstMs)} ms, over its ${route.budgetMs} ms budget`);
  return problems;
};

export const runConformance = async (
  base: string,
  log: (line: string) => void = () => {},
): Promise<ConformanceReport> => {
  const set = loadRouteSetDir(NodePath.join(ROUTES_DIR, "providers"));
  const lines: string[] = [];
  let passed = true;
  const report = (ok: boolean, label: string, detail: string): void => {
    if (!ok) passed = false;
    const line = `${ok ? "ok  " : "FAIL"} ${label}${detail === "" ? "" : `: ${detail}`}`;
    lines.push(line);
    log(line);
  };
  const route = (name: string): Route => set.routes.find((r) => r.name === name)!;
  const step = async (
    name: string,
    label: string,
    input: unknown,
    options: CallOptions & {
      stream?: boolean;
      expect?: (result: Json, call: CallResult) => string[];
    } = {},
  ): Promise<Json | undefined> => {
    let call: CallResult;
    try {
      call = await callRoute(base, name, input, { timeoutMs: REPLY_TIMEOUT_MS, ...options });
    } catch (cause) {
      report(false, label, `could not call: ${String(cause)}`);
      return undefined;
    }
    const problems = judgeCall(set, route(name), call, options.stream === true);
    const result = isObject(call.result)
      ? call.result
      : isObject(call.events[0]?.data)
        ? (call.events[0].data as Json)
        : undefined;
    if (problems.length === 0 && result !== undefined && options.expect !== undefined)
      problems.push(...options.expect(result, call));
    report(
      problems.length === 0,
      label,
      problems.length === 0
        ? `${Math.round(call.firstMs)} ms / ${route(name).budgetMs} ms`
        : problems.join("; "),
    );
    const usable = problems.every((problem) => problem.includes("budget"));
    return usable ? result : undefined;
  };

  const providers = await step(
    "providers.list",
    "providers.list",
    {},
    {
      expect: (r) => {
        const first = (r.providers as Json[])[0];
        if (first === undefined) return ["serves no provider"];
        return (first.models as unknown[]).length === 0
          ? [`provider ${String(first.id)} has no model`]
          : [];
      },
    },
  );
  await step(
    "providers.list",
    "providers.list watch",
    { watch: true },
    { stream: true, onEvent: () => false },
  );
  await step("threads.list", "threads.list", {});
  const provider = (providers?.providers as Json[] | undefined)?.[0];
  if (provider === undefined) {
    report(false, "threads.start", "skipped: no provider to start on");
    return { passed, lines };
  }

  let known: Set<unknown> | undefined;
  let newId: unknown;
  let subscribed!: () => void;
  const watching = new Promise<void>((resolve) => (subscribed = resolve));
  const listWatch = step(
    "threads.list",
    "threads.list watch: snapshot, then the new thread",
    { watch: true },
    {
      stream: true,
      timeoutMs: 10_000,
      onEvent: (event) => {
        if (!isObject(event.data)) return;
        if (event.event === "snapshot" && Array.isArray(event.data.threads)) {
          known = new Set(event.data.threads.map((thread) => (thread as Json).id));
          subscribed();
          return;
        }
        if (event.event !== "thread.updated" || !isObject(event.data.thread)) return;
        if (known === undefined || known.has(event.data.thread.id)) return;
        newId = event.data.thread.id;
        return false;
      },
      expect: () => (newId === undefined ? ["no thread.updated for the started thread"] : []),
    },
  );
  await Promise.race([watching, listWatch]);
  const model = ((provider.models as Json[])[0] as Json).id;
  const started = await step(
    "threads.start",
    "threads.start",
    {
      provider: provider.id,
      model,
      cwd: null,
      title: "Conformance",
      text: "Say hello.",
    },
    {
      expect: (r) => {
        const thread = r.thread as Json;
        const problems: string[] = [];
        if (thread.provider !== provider.id)
          problems.push(
            `thread.provider is ${String(thread.provider)}, sent ${String(provider.id)}`,
          );
        if (r.runId === null) problems.push("runId is null although a first message was sent");
        return problems;
      },
    },
  );
  const startedId = (started?.thread as Json | undefined)?.id as string | undefined;
  await listWatch;
  if (newId !== undefined && startedId !== undefined && newId !== startedId)
    report(
      false,
      "threads.list watch",
      `thread.updated named ${String(newId)}, not the started thread`,
    );
  if (startedId === undefined) return { passed, lines };

  const replied =
    (minimum: number) =>
    (r: Json): string[] => {
      const thread = r.thread as Json;
      const rows = r.rows as Json[];
      const problems: string[] = [];
      if (thread.status === "running") problems.push("ended while the thread is still running");
      if (!rows.some((row) => row.kind === "user_message")) problems.push("no user_message row");
      const answers = rows.filter(
        (row) => row.kind === "assistant_message" && row.status === "completed",
      );
      if (answers.length < minimum)
        problems.push(`${answers.length} completed assistant_message rows, expected ${minimum}`);
      const ordinals = rows.map((row) => row.ordinal as number);
      if (ordinals.some((ordinal, index) => index > 0 && ordinal <= ordinals[index - 1]!))
        problems.push("rows out of ordinal order");
      return problems;
    };
  await step(
    "threads.follow",
    "threads.follow untilIdle: snapshot, changes, then the reply",
    { threadId: startedId, watch: true, untilIdle: true },
    {
      stream: true,
      expect: replied(1),
    },
  );
  await step("threads.follow", "threads.follow", { threadId: startedId }, { expect: replied(1) });
  await step("threads.send", "threads.send", { threadId: startedId, text: "Say goodbye." });
  await step(
    "threads.follow",
    "threads.follow untilIdle after send",
    { threadId: startedId, watch: true, untilIdle: true },
    {
      stream: true,
      expect: replied(2),
    },
  );
  await step(
    "threads.stop",
    "threads.stop on an idle thread",
    { threadId: startedId },
    {
      expect: (r) => (r.stopped === false ? [] : ["stopped a reply on an idle thread"]),
    },
  );

  const unknown = await callRoute(base, "threads.nonexistent", {}).catch(() => undefined);
  report(
    unknown?.error?.code === RPC_ERRORS.methodNotFound,
    "unknown route answers -32601",
    unknown?.error === undefined ? "answered without an error" : `${unknown.error.code}`,
  );
  const invalid = await callRoute(base, "threads.send", { text: 1 }).catch(() => undefined);
  report(
    invalid?.error?.code === RPC_ERRORS.invalidParams,
    "invalid input answers -32602",
    invalid?.error === undefined ? "answered without an error" : `${invalid.error.code}`,
  );

  log(passed ? "PASS providers API" : "FAIL providers API");
  return { passed, lines };
};
