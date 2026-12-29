// external: What the files copied from T3 Code (recordings/t3code) import from the rest of it, as little as they use.
// recorded.ts hands them this file for each of those names.
import * as NodeAssert from "node:assert/strict";
import * as NodeUtil from "node:util";

const { stripVTControlCharacters } = NodeUtil;

const id = { make: (value: string) => value };
export {
  id as CommandId,
  id as MessageId,
  id as ProjectId,
  id as ThreadId,
  id as ProviderInstanceId,
  id as ProviderDriverKind,
};

export const isOrchestrationV2WorkActive = (status: string) =>
  ["pending", "running", "waiting"].includes(status);
export const claudeBackgroundWakeResultLabel = (wake: number) => `result:background-wake:${wake}`;
// external: What a chat that handed the run over is told of it: what it said last, and why it was stopped.
export const subagentResultForRun = (projection: any, run: any) => ({
  text: projection.turnItems
    .filter((item: any) => item.runId === run.id)
    .filter((item: any) => ["assistant_message", "system_notice"].includes(item.type))
    .map((item: any) => item.text ?? item.message)
    .join("\n"),
});
export const hasProperty = (value: any, key: string) =>
  typeof value === "object" && value !== null && key in value;

// external: A command's output as its last screen shows it: a carriage return writes over the line.
export const normalizeTerminalOutput = (output: string) => ({ text: output });
export const terminalOutputPlainText = (output: string) =>
  stripVTControlCharacters(output)
    .split("\n")
    .map((line) => line.replace(/\r$/, "").split("\r").at(-1))
    .join("\n");

const shown = (value: unknown) => (JSON.stringify(value) ?? "undefined").slice(0, 500);
const check = (holds: boolean, words: string, note?: string) => {
  if (!holds) throw new Error(note ? `${note}: ${words}` : words);
};
const same = (one: unknown, other: unknown) => {
  try {
    NodeAssert.deepStrictEqual(one, other);
    return true;
  } catch {
    return false;
  }
};
const holds = (all: any, one: any) =>
  typeof all === "string" ? all.includes(one) : [...(all ?? [])].includes(one);
const within = (all: any, part: any) =>
  Array.isArray(all)
    ? all.some((one) => same(one, part))
    : Object.keys(part).every((key) => same(all?.[key], part[key]));

const isSame = (one: any, other: any, note?: string) =>
  check(same(one, other), `is ${shown(one)}, not ${shown(other)}`, note);

// external: The names of Chai's `assert`.
export const assert: Record<string, (...given: any[]) => void> = {
  fail: (note) => check(false, note),
  equal: (one, other, note) => check(one === other, `is ${shown(one)}, not ${shown(other)}`, note),
  notEqual: (one, other, note) => check(one !== other, `is ${shown(one)}`, note),
  deepEqual: isSame,
  deepStrictEqual: isSame,
  lengthOf: (one, count, note) =>
    check(one?.length === count, `has ${one?.length}, not ${count}: ${shown(one)}`, note),
  isDefined: (one, note) => check(one !== undefined, "is missing", note),
  isUndefined: (one, note) => check(one === undefined, `is ${shown(one)}`, note),
  isNull: (one, note) => check(one === null, `is ${shown(one)}, not null`, note),
  isNotNull: (one, note) => check(one !== null, "is null", note),
  isTrue: (one, note) => check(one === true, `is ${shown(one)}, not true`, note),
  isFalse: (one, note) => check(one === false, `is ${shown(one)}, not false`, note),
  isString: (one, note) => check(typeof one === "string", `is ${shown(one)}, no text`, note),
  isNotEmpty: (one, note) =>
    check((one?.length ?? Object.keys(one ?? {}).length) > 0, "is empty", note),
  isAbove: (one, least, note) => check(one > least, `is ${one}, not above ${least}`, note),
  isAtLeast: (one, least, note) => check(one >= least, `is ${one}, under ${least}`, note),
  isBelow: (one, most, note) => check(one < most, `is ${one}, not below ${most}`, note),
  isAtMost: (one, most, note) => check(one <= most, `is ${one}, over ${most}`, note),
  match: (one, shape, note) => check(shape.test(one), `${shown(one)} is not ${shape}`, note),
  include: (all, one, note) =>
    check(
      typeof one === "object" ? within(all, one) : holds(all, one),
      `${shown(all)} has no ${shown(one)}`,
      note,
    ),
  notInclude: (all, one, note) => check(!holds(all, one), `${shown(all)} has ${shown(one)}`, note),
  deepInclude: (all, one, note) =>
    check(within(all, one), `${shown(all)} has no ${shown(one)}`, note),
  includeDeepMembers: (all, some, note) =>
    check(
      some.every((one: any) => within(all, one)),
      `${shown(all)} lacks some of ${shown(some)}`,
      note,
    ),
  includeMembers: (all, some, note) =>
    check(
      some.every((one: any) => holds(all, one)),
      `${shown(all)} lacks some of ${shown(some)}`,
      note,
    ),
  sameMembers: (all, some, note) =>
    check(same([...all].sort(), [...some].sort()), `is ${shown(all)}, not ${shown(some)}`, note),
  notProperty: (one, key, note) => check(!hasProperty(one, key), `has ${key}`, note),
};
