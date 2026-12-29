// external: Conversations recorded for another app (MIT, © 2026 Wing; NOTICE says which, at its commit 77a11ca), which T3 Code has
// none of. The Claude and Codex ones are of the real CLIs; those of Muse are written by hand after its protocol, but for the approval's.
import { assert } from "../../recorded_t3.ts";
import * as NodeFS from "node:fs";

const { readFileSync } = NodeFS;

const file = (name: string) => new URL(`./${name}.ndjson`, import.meta.url);
const root = (result: any): any => [...result.projections.values()][0];
// As in T3 Code, the agent of an agent is a chat of the root's too, and its row hangs off the one that began it.
const under = (of: any, id: string): any[] =>
  of.subagents.filter((one: any) => one.parentNodeId === id);
const children = (result: any, of: any): any[] =>
  [...result.projections.values()].filter(
    (one: any) => one.thread.lineage.parentThreadId === of.thread.id,
  );
const statuses = (of: any) => of.runs.map((run: any) => run.status);
const items = (of: any, type: string): any[] =>
  of.turnItems.filter((item: any) => item.type === type);
const texts = (of: any) => items(of, "assistant_message").map((item) => item.text.trim());
const failures = (of: any) => items(of, "error").map((item) => item.failure?.message);

const play = (
  name: string,
  driver: string,
  model: string,
  assertOutput: (result: any) => void,
  steps: any[] = [],
  asks = false,
) => {
  const { prompts } = JSON.parse(readFileSync(file(name), "utf8").split("\n", 1)[0]!).metadata;
  const [first, ...more] = prompts.map((text: string) => ({ type: "message", text }));
  return {
    name: `wing_${name.replace(/^\w+?_/, "")}.${driver.replace("Agent", "")}`,
    buildInput: () => ({
      steps: [first, ...steps, ...more],
      ...(asks ? { runtimeMode: "approval-required" } : {}),
    }),
    variant: { driver, modelSelection: { model }, assertOutput, transcriptFile: file(name) },
  };
};
const muse = (name: string, assertOutput: any, steps?: any[], asks?: boolean) =>
  play(name, "muse", "muse-spark-1.3-contributor", assertOutput, steps, asks);
const claude = (name: string, assertOutput: any) =>
  play(name, "claudeAgent", "claude-sonnet-4-6", assertOutput);

export const WING_PLAYS = [
  muse(
    "muse_approval_stages",
    (result: any) => {
      const chat = root(result);
      assert.deepEqual(statuses(chat), ["completed"]);
      assert.deepEqual(
        chat.runtimeRequests.map((one: any) => one.decision),
        ["accept"],
      );
      assert.deepEqual(
        items(chat, "approval_request").map((item) => [item.prompt, item.reason]),
        [
          [
            "touch out/muse-approved.txt",
            "Step 2 of 2 in: mkdir -p out && touch out/muse-approved.txt",
          ],
        ],
        "each part is asked for by itself, and the first was answered before the second",
      );
    },
    [{ type: "approve_next_runtime_request" }, { type: "approve_next_runtime_request" }],
    true,
  ),
  muse(
    "muse_question",
    (result: any) => {
      assert.deepEqual(statuses(root(result)), ["completed"]);
      assert.deepEqual(texts(root(result)), ["Checked the changed files."]);
    },
    [{ type: "answer_next_user_input_request", answers: { q1: "Changed" } }],
    true,
  ),
  muse(
    "muse_question_dismissed",
    (result: any) => {
      assert.deepEqual(statuses(root(result)), ["completed"]);
      assert.deepEqual(texts(root(result)), ["Went ahead without an answer."]);
    },
    [{ type: "answer_next_user_input_request", skips: true }],
    true,
  ),
  muse("muse_crash", (result: any) => {
    assert.deepEqual(statuses(root(result)), ["failed"]);
    assert.include(failures(root(result)).join(), "Muse exited unexpectedly");
  }),
  muse("muse_refused", (result: any) => {
    const chat = root(result);
    assert.deepEqual(statuses(chat), ["failed"]);
    assert.include(failures(chat).join(), "usage limit reached");
  }),
  muse("muse_resume", (result: any) => {
    assert.deepEqual(statuses(root(result)), ["completed", "completed"]);
    assert.deepEqual(texts(root(result)), ["First answer.", "Back again."]);
  }),
  muse("muse_resume_missing", (result: any) => {
    assert.deepEqual(statuses(root(result)), ["completed", "completed"]);
    assert.deepEqual(texts(root(result)), ["First answer.", "Fresh start."]);
    assert.deepEqual(
      items(root(result), "handoff").map((item) => [item.title, item.strategy]),
      [["Recovered context", "full_thread_summary"]],
    );
  }),
  claude("claude_background_agent", (result: any) => {
    const chat = root(result);
    assert.isTrue(statuses(chat).every((one: string) => one === "completed"));
    assert.equal(texts(chat)[0], "LAUNCHED");
    assert.include(texts(chat).at(-1), "completed successfully");
    const [agent, ...others] = children(result, chat);
    assert.lengthOf(others, 0);
    assert.deepEqual(texts(agent), ["DONE."]);
    assert.lengthOf(items(agent, "command_execution"), 1);
    assert.equal(chat.subagents[0].status, "completed");
  }),
  claude("claude_forwarded_agent", (result: any) => {
    const chat = root(result);
    assert.deepEqual(statuses(chat), ["completed"]);
    assert.deepEqual(texts(chat), ["ok"]);
    const [agent, ...others] = children(result, chat);
    assert.lengthOf(others, 0);
    const shown = agent.turnItems.flatMap((item: any) =>
      item.type === "command_execution"
        ? [item.input]
        : item.type === "assistant_message"
          ? [item.text.split("\n")[0]]
          : [],
    );
    assert.deepEqual(shown, ["The sky is blue.", "echo hi", "The grass is green."]);
  }),
  claude("claude_forked_skill", (result: any) => {
    const chat = root(result);
    assert.deepEqual(statuses(chat), ["completed"]);
    assert.lengthOf(texts(chat), 1, "only the chat's own answer");
    const [skill, ...others] = under(chat, chat.runs[0].rootNodeId);
    assert.lengthOf(others, 0);
    assert.lengthOf(under(chat, skill.id), 2, "the skill's two agents are under it");
    assert.isTrue(chat.subagents.every((one: any) => one.status === "completed"));
  }),
  claude("claude_typed_fork", (result: any) => {
    const chat = root(result);
    assert.deepEqual(statuses(chat), ["completed"]);
    assert.deepEqual(texts(chat), ["alpha bravo"]);
    const [command, ...others] = under(chat, chat.runs[0].rootNodeId);
    assert.lengthOf(others, 0);
    assert.lengthOf(under(chat, command.id), 2, "the command's two agents are under it");
  }),
  claude("claude_typed_fork_steps", (result: any) => {
    const chat = root(result);
    assert.deepEqual(statuses(chat), ["completed"]);
    assert.deepEqual(texts(chat), ["steps done"]);
    const [command, ...others] = children(result, chat);
    assert.lengthOf(others, 0);
    assert.lengthOf(items(command, "command_execution"), 3, "its steps are in its own chat");
  }),
  play("codex_two_agents", "codex", "gpt-5.6-sol", (result: any) => {
    const chat = root(result);
    assert.deepEqual(statuses(chat), ["completed"]);
    assert.equal(texts(chat).at(-1), "DONE");
    const agents = children(result, chat);
    assert.lengthOf(agents, 2);
    assert.isTrue(chat.subagents.every((one: any) => one.status === "completed"));
    assert.deepEqual(agents.map((one) => texts(one).at(-1)!.split(/[ ;]/)[0]).sort(), [
      "alpha",
      "beta",
    ]);
  }),
];
