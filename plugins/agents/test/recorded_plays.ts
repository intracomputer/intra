// external: Every play: T3's list, one for each provider, those its tests tell apart from the list, ours of Cursor, and Wing's.
import * as shared from "./recordings/t3code/shared.ts";
import { assertNativeSteerOutput } from "./recordings/t3code/message_steering/shared_output.ts";
import { ORCHESTRATOR_REPLAY_FIXTURES } from "./recordings/t3code/index.ts";
import { CURSOR_FIXTURES, CURSOR_MODEL_SELECTION } from "./recordings/cursor/plays.ts";
import { assert } from "./recorded_t3.ts";
import { WING_PLAYS } from "./recordings/wing/plays.ts";
import * as NodeFS from "node:fs";

const { existsSync, readFileSync } = NodeFS;

const recording = (path: string) => new URL(`./recordings/${path}.ndjson`, import.meta.url);
const prompts = (path: string): string[] =>
  JSON.parse(readFileSync(recording(path), "utf8").split("\n", 1)[0]!).metadata.prompts;
const said = (projection: any) =>
  projection.turnItems.flatMap((item: any) =>
    ["user_message", "assistant_message"].includes(item.type)
      ? [`${item.type.split("_")[0]}:${item.text}`]
      : [],
  );

function resumed(result: any, transcript: any) {
  shared.assertBaseProjection({
    result,
    transcript,
    runCount: 2,
    runStatuses: ["completed", "completed"],
  });
  const projection: any = shared.projectionFor(result, transcript.scenario);
  shared.assertSemanticProjectionIntegrity(projection);
  shared.assertRunOrdinals(projection, [1, 2]);
  shared.assertConversationMessageRoles(projection, ["user", "assistant", "user", "assistant"]);
  shared.assertTurnItemTypes(projection, ["user_message", "assistant_message"]);
  shared.assertUserMessagesInclude(projection, [
    shared.PROVIDER_THREAD_RESUME_FIRST_PROMPT,
    shared.PROVIDER_THREAD_RESUME_SECOND_PROMPT,
  ]);
  shared.assertAssistantTextIncludes(
    projection,
    "provider thread resume fixture first turn complete",
  );
  shared.assertAssistantTextIncludes(
    projection,
    "provider thread resume fixture second turn complete",
  );
  assert.lengthOf(projection.providerThreads, 1);
}

function agentResumed(result: any, transcript: any) {
  const projection: any = shared.projectionFor(result, transcript.scenario);
  shared.assertSemanticProjectionIntegrity(projection);
  assert.lengthOf(projection.subagents, 1);
  assert.equal(projection.subagents[0].status, "completed");
  const children: any[] = [...result.projections.values()].filter(
    (one: any) => one.thread.lineage.parentThreadId === projection.thread.id,
  );
  assert.lengthOf(children, 1);
  const [child] = children;
  assert.equal(child.thread.id, projection.subagents[0].childThreadId);
  assert.deepEqual(child.thread.modelSelection, {
    instanceId: "claudeAgent",
    model: "claude-sonnet-5",
  });
  const words = said(child);
  assert.deepEqual(
    words.map((one: string) => one.slice(0, one.indexOf(":"))),
    ["user", "assistant", "user", "assistant"],
  );
  assert.include(words[0], "Your job is just the file");
  assert.include(words[1], "is 1 line long");
  assert.include(words[2], "Look again at");
  assert.include(words[3], "Bug/edge case found and fixed");
  assert.lengthOf(
    child.turnItems.filter((item: any) => item.type === "command_execution"),
    3,
  );
  assert.isFalse(
    said(projection).some((one: string) => one.includes("Bug/edge case found")),
    "the agent's reply is in the chat that started it",
  );
}

function forked(result: any) {
  const all: any[] = [...result.projections.values()];
  assert.lengthOf(all, 2);
  const [, fork] = all;
  shared.assertSemanticProjectionIntegrity(fork);
  assert.deepEqual(
    fork.runs.map((run: any) => run.status),
    ["completed"],
  );
  assert.include(said(fork).at(-1), "fork native ok");
  assert.equal(
    new Set(all.map((one) => one.providerThreads.at(-1).nativeThreadRef.nativeId)).size,
    2,
  );
}

// external: Agents known only by the protocol are one provider there; here each is one, and Grok Build plays them. It goes on
// in the same turn when it is steered, with the same messages to it.
function asGrok(play: any): any {
  if (play.variant.driver !== "acpRegistry") return play;
  const { name, variant } = play;
  const expected = name.startsWith("message_steering.")
    ? assertNativeSteerOutput
    : variant.assertOutput;
  const assertOutput = (result: any, transcript: any) => {
    for (const { thread } of result.projections.values()) thread.providerInstanceId = "acpRegistry";
    return expected(result, transcript);
  };
  return { ...play, variant: { ...variant, assertOutput } };
}

// external: Where to sign in is said as it is here.
const SIGN_IN = "Sign in to Claude in Settings, then";
const T3_SIGN_IN =
  "Sign in to Claude Code in this provider's settings, or run `claude auth login` on this environment's machine, then";

function asSignedOut(play: any): any {
  if (play.name !== "claude_result_is_error.claude") return play;
  const { variant } = play;
  const assertOutput = (result: any, transcript: any) => {
    const projections = JSON.parse(
      JSON.stringify([...result.projections]).replaceAll(SIGN_IN, T3_SIGN_IN),
    );
    variant.assertOutput({ ...result, projections: new Map(projections) }, transcript);
  };
  return { ...play, variant: { ...variant, assertOutput } };
}

// external: What a helper runs is a command here, and any tool in T3's app.
function asCommand(play: any): any {
  if (play.name !== "kiro_subagent_interrupt.kiro") return play;
  const { buildInput, variant } = play;
  const steps = buildInput().steps.map((step: any) =>
    step.type === "interrupt" ? { ...step, waitForTurnItemType: "command_execution" } : step,
  );
  const named = (item: any) =>
    item.type === "command_execution" ? { ...item, type: "dynamic_tool" } : item;
  const assertOutput = (result: any, transcript: any) => {
    const projections = new Map(
      [...result.projections].map(([id, one]: any) => [
        id,
        one.thread.lineage.parentThreadId ? { ...one, turnItems: one.turnItems.map(named) } : one,
      ]),
    );
    variant.assertOutput({ ...result, projections }, transcript);
  };
  return { ...play, buildInput: () => ({ steps }), variant: { ...variant, assertOutput } };
}

const own = (
  name: string,
  driver: string,
  path: string,
  modelSelection: any,
  assertOutput: any,
  second: any[],
  texts?: string[],
) => {
  const provider = driver === "claudeAgent" ? "claude" : driver;
  const [first, then] = texts ?? prompts(path);
  const steps = [
    { type: "message", text: first },
    ...second.map((step) => ({ text: then, ...step })),
  ];
  return {
    name: `${name}.${provider}`,
    buildInput: () => ({ steps }),
    variant: { driver, modelSelection, assertOutput, transcriptFile: recording(path) },
  };
};
const restarted = [{ type: "restart_program" }, { type: "message" }];

export const plays: any[] = [
  ...[...ORCHESTRATOR_REPLAY_FIXTURES, ...CURSOR_FIXTURES].flatMap((fixture: any) =>
    fixture.providers
      // external: T3's Cursor is Cursor's SDK, ours its command line, and OpenCode 1 is over: those recordings aren't here.
      .filter((variant: any) => existsSync(variant.transcriptFile))
      .map((variant: any) => ({
        name: `${fixture.name}.${variant.driver.replace("Agent", "")}`,
        buildInput: fixture.buildInput,
        variant,
      }))
      .map(asGrok)
      .map(asCommand)
      .map(asSignedOut),
  ),
  own(
    "provider_thread_resume",
    "codex",
    "t3code/provider_thread_resume/codex_transcript",
    shared.CODEX_MODEL_SELECTION,
    resumed,
    restarted,
    [shared.PROVIDER_THREAD_RESUME_FIRST_PROMPT, shared.PROVIDER_THREAD_RESUME_SECOND_PROMPT],
  ),
  own(
    "provider_thread_resume",
    "cursor",
    "cursor/provider_thread_resume",
    CURSOR_MODEL_SELECTION,
    resumed,
    restarted,
    [shared.PROVIDER_THREAD_RESUME_FIRST_PROMPT, shared.PROVIDER_THREAD_RESUME_SECOND_PROMPT],
  ),
  own(
    "claude_subagent_resume_after_restart",
    "claudeAgent",
    "t3code/claude_subagent_resume_after_restart/claude_transcript",
    shared.CLAUDE_MODEL_SELECTION,
    agentResumed,
    restarted,
  ),
  own(
    "thread_fork_native",
    "claudeAgent",
    "claude_fork_native",
    shared.CLAUDE_MODEL_SELECTION,
    forked,
    [{ type: "fork" }],
  ),
  ...WING_PLAYS,
];
