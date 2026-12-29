// external: Conversations with Cursor over the Agent Client Protocol, asked what T3 Code's recordings ask and held to its
// expectations. Recorded for Intra: T3's own of Cursor are of its SDK.
import { assert } from "@effect/vitest";

import { messageSteeringInput } from "../t3code/message_steering/input.ts";
import { assertNativeSteerOutput } from "../t3code/message_steering/shared_output.ts";
import { assertMultiTurnOutput } from "../t3code/multi_turn/codex_output.ts";
import { multiTurnInput } from "../t3code/multi_turn/input.ts";
import { proposedPlanInput } from "../t3code/proposed_plan/input.ts";
import { assertProposedPlanOutput } from "../t3code/proposed_plan/codex_output.ts";
import { assertQueuedTurnOutput } from "../t3code/queued_turn/codex_output.ts";
import { queuedTurnInput } from "../t3code/queued_turn/input.ts";
import * as shared from "../t3code/shared.ts";
import { assertSimpleOutput } from "../t3code/simple/codex_output.ts";
import { simpleInput } from "../t3code/simple/input.ts";
import { subagentInput } from "../t3code/subagent/input.ts";
import { assertTurnInterruptOutput } from "../t3code/turn_interrupt/codex_output.ts";
import { turnInterruptInput } from "../t3code/turn_interrupt/input.ts";
import { turnInterruptMidToolKiroInput } from "../t3code/turn_interrupt_mid_tool/input.ts";
import { assertTurnInterruptMidToolOutput } from "../t3code/turn_interrupt_mid_tool/shared_output.ts";

export const CURSOR_MODEL_SELECTION = { instanceId: "cursor", model: "default" };
const TODO_PROMPT = shared.TODO_LIST_PROMPT.replace("update_plan tool", "to-do list tool");
const WRITE_PROMPT = shared.TOOL_CALL_WRITE_PROMPT.replace(
  "Use a local shell command or file edit only",
  "Use a local shell command only",
);

function told(result: any, transcript: any, status = "completed"): any {
  shared.assertBaseProjection({ result, transcript, runCount: 1, runStatuses: [status] });
  const projection: any = shared.projectionFor(result, transcript.scenario);
  shared.assertSemanticProjectionIntegrity(projection);
  return projection;
}

const types = (projection: any): string[] => projection.turnItems.map((item: any) => item.type);

function assertTodoList(result: any, transcript: any) {
  const projection = told(result, transcript);
  shared.assertAssistantTextIncludes(projection, "todo list fixture complete");
  const lists = projection.plans.filter((plan: any) => plan.kind === "todo_list");
  assert.lengthOf(lists, 1);
  assert.deepEqual(
    lists[0].steps.map((step: any) => [step.text, step.status]),
    [
      ["inspect package.json", "completed"],
      ["inspect tsconfig.json", "completed"],
      ["report completion", "completed"],
    ],
  );
  const names = projection.turnItems.map((item: any) => item.title ?? "");
  assert.isFalse(
    names.some((name: string) => name.includes("TODO")),
    "the list is not a tool call too",
  );
}

function assertWrite(result: any, transcript: any) {
  const projection = told(result, transcript);
  assert.deepEqual(
    projection.runtimeRequests.map((one: any) => [one.kind, one.status, one.decision]),
    [["command", "resolved", "accept"]],
  );
  const card = projection.turnItems.find((item: any) => item.type === "approval_request");
  const command = projection.turnItems.find((item: any) => item.type === "command_execution");
  assert.equal(card.prompt, command.input);
  assert.deepEqual(
    card.options.map((option: any) => option.decision),
    ["accept", "decline", "cancel"],
  );
  assert.equal(command.status, "completed");
  assert.equal(command.exitCode, 0);
  assert.include(command.output, "codex app-server approval fixture");
}

function assertSubagents(result: any, transcript: any) {
  const projection = told(result, transcript);
  assert.lengthOf(projection.subagents, 2);
  assert.isFalse(
    types(projection).includes("dynamic_tool"),
    "what the helpers do is in chats of their own",
  );
  for (const helper of projection.subagents) {
    assert.equal(helper.status, "completed");
    assert.include(["Read package.json", "Read tsconfig.json"], helper.title);
    const child: any = result.projections.get(helper.childThreadId);
    assert.equal(child.thread.lineage.parentThreadId, projection.thread.id);
    shared.assertTurnItemTypes(child, ["user_message", "dynamic_tool", "assistant_message"]);
    shared.assertUserMessagesInclude(child, [helper.prompt]);
    const last = child.turnItems.findLast((item: any) => item.type === "assistant_message");
    assert.equal(helper.result.trim(), last.text.trim());
  }
}

function assertUpgrade(result: any, transcript: any) {
  const projection = told(result, transcript, "failed");
  assert.isFalse(types(projection).includes("assistant_message"), "it is no answer");
  const error = projection.turnItems.find((item: any) => item.type === "error");
  assert.include(error.failure.message, "Your Cursor plan doesn't include this model.");
}

const play = (name: string, buildInput: any, assertOutput: any, more: any = {}) => ({
  name,
  buildInput,
  providers: [
    {
      driver: "cursor",
      transcriptFile: new URL(`./${more.file ?? name}.ndjson`, import.meta.url),
      modelSelection: more.model ?? CURSOR_MODEL_SELECTION,
      runtimePolicyOverride: more.policy,
      assertOutput,
    },
  ],
});
const steps =
  (...all: any[]) =>
  () => ({ steps: all });

export const CURSOR_FIXTURES: any[] = [
  play("simple", simpleInput, assertSimpleOutput),
  play("multi_turn", multiTurnInput, assertMultiTurnOutput),
  play("queued_turn", queuedTurnInput, assertQueuedTurnOutput, { file: "multi_turn" }),
  play("message_steering", messageSteeringInput, assertNativeSteerOutput),
  play("turn_interrupt", turnInterruptInput, assertTurnInterruptOutput),
  play("turn_interrupt_mid_tool", turnInterruptMidToolKiroInput, assertTurnInterruptMidToolOutput),
  play("todo_list", steps({ type: "message", text: TODO_PROMPT }), assertTodoList),
  play("proposed_plan", proposedPlanInput, assertProposedPlanOutput),
  play("subagent", subagentInput, assertSubagents),
  play(
    "tool_call_read_only_on_request",
    steps({ type: "message", text: WRITE_PROMPT }, { type: "approve_next_runtime_request" }),
    assertWrite,
    { policy: shared.READ_ONLY_ON_REQUEST_POLICY },
  ),
  play("cursor_upgrade", simpleInput, assertUpgrade, {
    model: { instanceId: "cursor", model: "grok-4.7" },
  }),
];
