// external: T3 Code's recorded conversations (recordings/t3code), played through a hub as the screens would, and
// what the program stored held to what T3 expects. The stand-in CLIs play the other side (replay.py).
//   node recorded.ts '{"url", "token", "db", "plays", "work", "at_once", "names"}', or '{"list": true}' for the names
// One JSON line for each play; `{"restart": name}` asks for the program to be started again, answered on stdin.
import * as NodeChildProcess from "node:child_process";
import * as NodeFS from "node:fs";
import * as NodeModule from "node:module";
import * as NodePath from "node:path";
import * as NodeReadline from "node:readline";
import * as NodeStream from "node:stream";
import * as NodeTimersPromises from "node:timers/promises";
import * as NodeURL from "node:url";
import { Chats } from "./recorded_chat.ts";

const { execFileSync } = NodeChildProcess;
const { copyFileSync, existsSync, mkdirSync, readFileSync, renameSync, writeFileSync } = NodeFS;
const { registerHooks } = NodeModule;
const { dirname, join } = NodePath;
const { createInterface } = NodeReadline;
const { Readable } = NodeStream;
const { setTimeout: sleep } = NodeTimersPromises;
const { fileURLToPath } = NodeURL;

registerHooks({
  resolve: (name, context, next) =>
    /^(@effect|effect|@t3tools)\/|\/orchestration-v2\//.test(name)
      ? { url: new URL("./recorded_t3.ts", import.meta.url).href, shortCircuit: true }
      : next(name, context),
});

const asked = JSON.parse(process.argv[2]!);
const { plays } = await import("./recorded_plays.ts");
if (asked.list) {
  console.log(JSON.stringify(plays.map((play: any) => play.name)));
  process.exit(0);
}
const answers = createInterface({ input: process.stdin })[Symbol.asyncIterator]();
const chats = new Chats(asked.db);
const PROVIDERS: Record<string, string> = {
  claudeAgent: "claude-code",
  codex: "codex",
  muse: "muse",
  opencode: "opencode",
  kiro: "kiro",
  cursor: "cursor",
  fx: "fx",
  pi: "pi",
  acpRegistry: "grok",
};
const TURN_ENDS = ["turn/completed", "result", "response:session/prompt"];
const WAIT_MS = asked.wait_ms ?? 8000;

async function call(method: string, params: unknown): Promise<any> {
  const response = await fetch(`${asked.url}/rpc`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Authorization: `Bearer ${asked.token}` },
    body: JSON.stringify({ jsonrpc: "2.0", id: 1, method, params }),
  });
  const answer: any = await response.json();
  if (answer.error) throw new Error(`${method}: ${answer.error.message}`);
  return answer.result;
}

// external: What a screen that follows the chat sees each running command print, as T3's CommandOutputRecorder.ts keeps it.
async function watchCommands(
  threadId: string,
  seen: Map<string, any>,
  told: (text: string) => void,
): Promise<void> {
  const response = await fetch(`${asked.url}/rpc`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Authorization: `Bearer ${asked.token}` },
    body: JSON.stringify({
      jsonrpc: "2.0",
      id: 1,
      method: "threads.follow",
      params: { threadId, watch: true },
    }),
  });
  const rows = new Map<string, any>();
  // T3 compares a colour as its own drawing writes it, without the reset before it.
  const heard = (row: any) => {
    const before = rows.get(row.id)?.text ?? "";
    rows.set(row.id, row);
    if (row.tool?.kind !== "command" || row.status !== "running" || row.text === before) return;
    const chunks = (seen.get(row.id)?.chunks ?? 0) + 1;
    seen.set(row.id, { chunks, output: { text: row.text.replaceAll("\u001b[0;", "\u001b[") } });
    told(row.text);
  };
  for await (const line of createInterface({ input: Readable.fromWeb(response.body as any) })) {
    const { event, data } = JSON.parse(line).params ?? {};
    if (event === "snapshot") data.rows.forEach(heard);
    if (event === "row.updated") heard(data.row);
    if (event !== "row.text") continue;
    const row = rows.get(data.rowId);
    const kept = Buffer.from(row.text).subarray(0, data.at);
    heard({ ...row, text: kept.toString() + data.delta });
  }
}

function permission(play: any, input: any): string {
  const policy = play.variant.runtimePolicyOverride?.approvalPolicy;
  if (input.interactionMode === "plan") return "plan";
  if ((policy !== undefined && policy !== "never") || input.runtimeMode === "approval-required")
    return "ask";
  if (input.runtimeMode === "auto") return "auto";
  return input.runtimeMode === "auto-accept-edits" ? "edits" : "full";
}

async function run(play: any) {
  const input = play.buildInput();
  const steps: any[] = input.steps;
  const folder = join(asked.work, play.name);
  const file = (kind: string) => join(asked.plays, `${play.name}.${kind}`);
  const key = play.name.replace(".", "-");
  const { model, options = [] } = play.variant.modelSelection;
  const reasoning = options.find((one: any) =>
    ["effort", "reasoningEffort", "variant"].includes(one.id),
  )?.value;
  const gates = steps
    .filter((step) => step.type.startsWith("release_replay_gate"))
    .map((step) => step.label);
  const queues = gates.length === 0 && steps.some((step) => step.type === "queue_message");
  const captured = new Map<string, any>();
  const answered = new Set<string>();
  // external: One request can ask again, for the next part of a command.
  const asking = (one: any) =>
    one.id + chats.some(one.chat, "turnItems").find((item) => item.requestId === one.id)?.prompt;
  const commandOutput = new Map<string, any>();
  const watched = play.name.startsWith("command_output_streaming.");
  let chat = "";
  let root = "";
  let picked: string | undefined;
  let sent = 0;

  mkdirSync(folder, { recursive: true });
  for (const [path, text] of Object.entries(input.workspaceFiles ?? {})) {
    mkdirSync(dirname(join(folder, path)), { recursive: true });
    writeFileSync(join(folder, path), text as string);
  }
  if (input.workspaceFiles) {
    const git = (...words: string[]) =>
      execFileSync("git", ["-C", folder, "-c", "user.name=t", "-c", "user.email=t@t", ...words], {
        stdio: "ignore",
      });
    git("init", "-q");
    git("add", ".");
    git("commit", "-qm", "files");
  }
  writeFileSync(
    file("json"),
    JSON.stringify({
      recording: fileURLToPath(play.variant.transcriptFile),
      folder,
      through: play.variant.transcriptEntriesThroughLabel,
      held: [...gates, ...(queues ? TURN_ENDS : [])],
      permission: play.variant.runtimePolicyOverride === undefined,
      watched,
    }),
  );

  async function until(what: string, is: () => unknown): Promise<any> {
    // Since the recording last went on: one that plays slowly on a busy Mac is not stuck.
    for (let over = Date.now() + WAIT_MS, at = place(); ; await sleep(15)) {
      const found = is();
      if (found) return found;
      if (at !== (at = place())) over = Date.now() + WAIT_MS;
      if (existsSync(file("fault")))
        throw new Error(`the stand-in: ${readFileSync(file("fault"), "utf8")}`);
      if (Date.now() > over) {
        const runs = chats.some(chat, "runs").map((one) => one.status);
        throw new Error(
          `waited for ${what}; runs: ${runs}; the recording is at entry ${place() + 1}`,
        );
      }
    }
  }
  const runAt = (ordinal: number) =>
    chats.some(chat, "runs").find((one) => one.ordinal === ordinal);
  const idle = () => until("the chat to be idle", () => !chats.busy(chat));
  const held = (label: string) =>
    existsSync(file("held")) && readFileSync(file("held"), "utf8") === label;
  const release = (label: string) => writeFileSync(file(label.replace("/", "_")), "");
  const pending = () =>
    chats.some(chat, "providerThreads").flatMap((one) => one.pendingBackgroundTasks ?? []);
  const works = (ordinal: number) =>
    until(`run ${ordinal} to work`, () => {
      const one = runAt(ordinal);
      return (
        one?.status === "running" &&
        chats
          .some(chat, "providerTurns")
          .some((turn) => turn.runAttemptId === one.activeAttemptId && turn.status === "running")
      );
    });

  const kinds = readFileSync(play.variant.transcriptFile, "utf8")
    .trim()
    .split("\n")
    .map((line) => JSON.parse(line).type)
    .filter((kind) => ["expect_outbound", "emit_inbound", "runtime_exit"].includes(kind));
  const place = () =>
    existsSync(file("at")) ? JSON.parse(readFileSync(file("at"), "utf8"))[0] : 0;
  async function ended() {
    const at = place();
    if (kinds[at] !== "runtime_exit" && kinds[at - 1] !== "runtime_exit") return;
    await until("the CLI to end", () => kinds[place() - 1] === "runtime_exit");
    await sleep(200);
  }

  async function message(text: string) {
    if (sent > 0) await ended();
    sent += 1;
    if (sent > 1)
      return call("threads.send", {
        threadId: chat,
        text,
        model: picked,
        idempotencyKey: `${key}-${sent}`,
      });
    const { thread } = await call("threads.start", {
      provider: PROVIDERS[play.variant.driver],
      model,
      reasoning,
      cwd: folder,
      title: "Replayed",
      text,
      permission: permission(play, input),
      idempotencyKey: key,
    });
    chat = root = thread.id;
    // external: It ends when the program or this process does.
    if (watched)
      watchCommands(chat, commandOutput, (text) => {
        writeFileSync(file("seen.new"), text);
        renameSync(file("seen.new"), file("seen"));
      }).catch(() => {});
  }

  const failures = () =>
    chats
      .some(chat, "turnItems")
      .filter((item) => item.type === "error")
      .map((item) => `; the chat says: ${item.failure?.message}`)
      .join("");
  try {
    for (const [at, step] of steps.entries()) await take(step, at);
    await idle();
    await hold();
  } catch (error: any) {
    error.message += failures();
    throw error;
  }

  async function take(step: any, at: number) {
    const next = steps[at + 1];
    const asksNext = ["approve_next_runtime_request", "answer_next_user_input_request"].includes(
      next?.type,
    );
    switch (step.type) {
      case "message":
      case "queue_message": {
        // Counted before it is sent: on a busy Mac the agent has woken by itself, in a run more, by the time this is told.
        const own = chats.some(chat, "runs").length + 1;
        await message(step.text);
        const goesOn =
          asksNext ||
          [
            "interrupt",
            "queue_message",
            "release_replay_gate_after_waiting",
            "steer",
            "cancel_queued_run",
          ].includes(next?.type) ||
          (next?.type === "await_run_status" && next.targetRunIndex > own) ||
          next?.type === "capture_shell_snapshot";
        if (step.type === "queue_message" && queues && next?.type !== "queue_message")
          for (const label of TURN_ENDS) release(label);
        if (!goesOn) await idle();
        break;
      }
      case "steer":
        await works(step.targetRunIndex);
        sent += 1;
        await call("threads.steer", {
          threadId: chat,
          text: step.text,
          idempotencyKey: `${key}-${sent}`,
        });
        if (!asksNext) await idle();
        break;
      case "interrupt":
        await works(step.targetRunIndex);
        if (step.waitForTurnItemType) {
          const threads = () =>
            step.inSubagentThread
              ? chats
                  .some(chat, "subagents")
                  .map((one) => one.childThreadId)
                  .filter(Boolean)
              : [chat];
          await until(`a ${step.waitForTurnItemType}`, () =>
            threads().some((id) =>
              chats
                .some(id, "turnItems")
                .some(
                  (item) =>
                    item.type === step.waitForTurnItemType &&
                    (!step.waitForTurnItemStatus || item.status === step.waitForTurnItemStatus),
                ),
            ),
          );
        }
        await call("threads.stop", { threadId: chat });
        await idle();
        break;
      case "stop_background_work":
        await idle();
        captured.set("before-stop", { threads: chats.family(chat).map((id) => chats.shell(id)) });
        await call("threads.stop", { threadId: chat });
        await until("no work left behind", () => pending().length === 0);
        break;
      case "cancel_queued_run":
        await call("threads.steer-cancel", {
          threadId: chat,
          runId: runAt(step.targetRunIndex).userMessageId,
        });
        break;
      case "await_run_status":
        await until(
          `run ${step.targetRunIndex} ${step.status}`,
          () => runAt(step.targetRunIndex)?.status === step.status,
        );
        if (step.waitForTurnItemType)
          await until(`a ${step.waitForTurnItemType}`, () =>
            chats
              .some(chat, "turnItems")
              .some(
                (item) =>
                  item.runId === runAt(step.targetRunIndex).id &&
                  item.type === step.waitForTurnItemType,
              ),
          );
        break;
      case "capture_shell_snapshot":
        captured.set(step.key, { threads: chats.family(chat).map((id) => chats.shell(id)) });
        break;
      case "release_replay_gate":
        await until(`the recording to be at ${step.label}`, () => held(step.label));
        release(step.label);
        break;
      case "release_replay_gate_after_waiting":
        await until(
          `work left by run ${step.targetRunIndex}`,
          () =>
            held(step.label) &&
            runAt(step.targetRunIndex)?.status === "completed" &&
            pending().length > 0,
        );
        release(step.label);
        await until("no work left behind", () => pending().length === 0);
        break;
      case "approve_next_runtime_request":
      case "answer_next_user_input_request": {
        const request = await until("a request", () =>
          chats
            .family(chat)
            .flatMap((id) => chats.some(id, "runtimeRequests").map((one) => ({ ...one, chat: id })))
            .find(
              (one) =>
                one.status === "pending" &&
                !answered.has(asking(one)) &&
                // external: Its row in the chat is written after it, and is what a person answers.
                chats.some(one.chat, "turnItems").some((item) => item.requestId === one.id),
            ),
        );
        answered.add(asking(request));
        if (step.shellSnapshotKeyWhilePending)
          captured.set(step.shellSnapshotKeyWhilePending, {
            threads: chats.family(chat).map((id) => chats.shell(id)),
          });
        const asks = chats
          .some(request.chat, "turnItems")
          .filter((item) => item.requestId === request.id)
          .flatMap((item) => (item.questions ?? []).map((one: any) => one.id));
        const said = Object.entries(step.answers ?? {})
          .filter(([id]) => asks.length === 0 || asks.includes(id))
          .map(([id, answer]: any) => [id, [answer?.answers ?? answer].flat()]);
        await call("threads.answer", {
          threadId: request.chat,
          requestId: request.id,
          ...(step.skips
            ? {}
            : step.answers
              ? { answers: Object.fromEntries(said) }
              : { decision: step.decision ?? "accept" }),
        });
        if (!asksNext) await idle();
        break;
      }
      case "advance_clock":
        if (step.releasesProviderSession)
          await until("the session to be let go", () =>
            chats.some(chat, "providerSessions").every((one) => one.status === "stopped"),
          );
        break;
      case "restart_program":
        console.log(JSON.stringify({ restart: play.name }));
        await answers.next();
        break;
      case "set_model":
        picked = step.model;
        break;
      case "fork": {
        await ended();
        const made = await call("threads.fork", {
          threadId: chat,
          runId: step.fromRunIndex && runAt(step.fromRunIndex).id,
          id: `${key}-fork`,
        });
        chat = made.thread.id;
        await message(step.text);
        await idle();
        break;
      }
      default:
        throw new Error(`no step ${step.type}`);
    }
  }

  async function hold() {
    const transcript = readFileSync(play.variant.transcriptFile, "utf8")
      .trim()
      .split("\n")
      .map((line) => JSON.parse(line));
    const [about, entries] = transcript[0].entries
      ? [transcript[0], transcript[0].entries]
      : [transcript[0], transcript.slice(1)];
    const check = () => {
      if (existsSync(file("fault")))
        throw new Error(`the stand-in: ${readFileSync(file("fault"), "utf8")}`);
      play.variant.assertOutput(chats.result(root, captured, commandOutput), {
        ...about,
        scenario: about.scenario ?? play.name,
        provider: about.provider ?? play.variant.driver,
        entries,
      });
    };
    for (const over = Date.now() + 1500; ; await sleep(50)) {
      try {
        return check();
      } catch (error) {
        if (Date.now() > over) throw error;
      }
    }
  }
}

const left = plays.filter((play: any) => asked.names.includes(play.name));
await Promise.all(
  Array.from({ length: asked.at_once }, async () => {
    for (let play = left.shift(); play; play = left.shift()) {
      const began = Date.now();
      let wrong: string | undefined;
      try {
        await run(play);
      } catch (error: any) {
        const [where] = /[\w]+\/\w*output\.ts:\d+|shared\.ts:\d+/.exec(error.stack ?? "") ?? [""];
        wrong = `${error.message}${where && ` (${where})`}`;
      }
      console.log(JSON.stringify({ name: play.name, ms: Date.now() - began, wrong }));
    }
  }),
);
if (process.env.RECORDED_KEEP)
  for (const end of ["", "-wal", "-shm"])
    copyFileSync(asked.db + end, join(process.env.RECORDED_KEEP, `threads.sqlite${end}`));
process.exit(0);
