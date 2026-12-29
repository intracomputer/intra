// external: A chat as the Agents program stored it, in the shape T3 Code's tests read theirs in: its tables are T3's.
import * as NodeSqlite from "node:sqlite";

const ACTIVE = ["preparing", "queued", "starting", "running", "waiting"];
const BY_START = "ORDER BY COALESCE(started_at, ''),";
const T = "orchestration_v2_projection_";
// external: The order of each is the program's own (store/records.blood).
const RECORDS: Record<string, string> = {
  runs: `${T}runs WHERE thread_id = ?1 ORDER BY ordinal`,
  attempts: `${T}run_attempts WHERE thread_id = ?1 ORDER BY run_id, attempt_ordinal`,
  nodes: `${T}nodes WHERE thread_id = ?1 ${BY_START} node_id`,
  subagents: `${T}subagents WHERE thread_id = ?1 ${BY_START} subagent_id`,
  providerSessions: `${T}provider_sessions WHERE provider_session_id IN
    (SELECT provider_session_id FROM ${T}provider_session_bindings WHERE thread_id = ?1) ORDER BY updated_at, provider_session_id`,
  providerThreads: `${T}provider_threads WHERE thread_id = ?1
    OR owner_node_id IN (SELECT node_id FROM ${T}nodes WHERE thread_id = ?1)
    OR provider_thread_id IN (SELECT provider_thread_id FROM ${T}subagents WHERE thread_id = ?1)
    ORDER BY COALESCE(first_run_ordinal, 0), provider_thread_id`,
  providerTurns: `${T}provider_turns WHERE run_attempt_id IN (SELECT attempt_id FROM ${T}run_attempts WHERE thread_id = ?1)
    OR node_id IN (SELECT node_id FROM ${T}nodes WHERE thread_id = ?1) ORDER BY provider_thread_id, ordinal`,
  runtimeRequests: `${T}runtime_requests WHERE thread_id = ?1 ORDER BY created_at, runtime_request_id`,
  messages: `${T}messages AS message WHERE thread_id = ?1 ORDER BY COALESCE((SELECT MIN(ordinal) FROM ${T}turn_items AS item
    WHERE item.thread_id = message.thread_id AND json_extract(item.payload_json, '$.messageId') = message.message_id), 9007199254740991), created_at, message_id`,
  plans: `${T}plans WHERE thread_id = ?1 ORDER BY plan_id`,
  contextTransfers: `${T}context_transfers WHERE target_thread_id = ?1 ORDER BY updated_at, context_transfer_id`,
  turnItems: `${T}turn_items WHERE thread_id = ?1 ORDER BY ordinal, turn_item_id`,
  checkpointScopes: `${T}checkpoint_scopes WHERE thread_id = ?1 ORDER BY ordinal_within_parent, scope_id`,
  checkpoints: `${T}checkpoints WHERE thread_id = ?1 ORDER BY scope_id, ordinal_within_scope`,
};

// external: The store holds the source of a notification as T3's contract writes it for older apps; its tests read
// it as that contract reads it back.
const readSource = (item: any) => {
  const { kind, work, ...rest } = item.source ?? {};
  if (kind === "background_command")
    return { ...item, source: { kind: "command", commandCount: rest.commandCount } };
  if (work === "subagent") return { ...item, source: { kind: work, ...rest } };
  return item;
};

export class Chats {
  private readonly db: NodeSqlite.DatabaseSync;

  constructor(path: string) {
    this.db = new NodeSqlite.DatabaseSync(path, { readOnly: true });
    this.db.exec("PRAGMA busy_timeout = 5000");
  }

  private rows(from: string, id: string): any[] {
    return this.db
      .prepare(`SELECT payload_json AS json FROM ${from}`)
      .all(id)
      .map((row: any) => JSON.parse(row.json));
  }

  some(id: string, what: string): any[] {
    return this.rows(RECORDS[what]!, id);
  }

  thread(id: string): any {
    return this.rows(`${T}threads WHERE thread_id = ?1`, id)[0];
  }

  busy(id: string): boolean {
    return this.some(id, "runs").some((run) => ACTIVE.includes(run.status));
  }

  /** external: The chat, those it was forked to and those of its agents. */
  family(id: string): string[] {
    const all: any[] = this.db
      .prepare(
        `SELECT thread_id AS id, json_extract(payload_json, '$.lineage.parentThreadId') AS parent FROM ${T}threads`,
      )
      .all();
    const found = [id];
    for (const one of found)
      found.push(...all.filter((thread) => thread.parent === one).map((thread) => thread.id));
    return found;
  }

  projection(id: string): any {
    const all: any = { thread: this.thread(id) };
    for (const what of Object.keys(RECORDS)) all[what] = this.some(id, what);
    all.turnItems = all.turnItems.map(readSource);
    all.visibleTurnItems = all.turnItems.map((item: any, position: number) => ({
      position,
      visibility: "local",
      sourceThreadId: item.threadId,
      sourceItemId: item.id,
      item,
    }));
    return all;
  }

  shell(id: string): any {
    const thread = this.thread(id);
    const runs = this.some(id, "runs");
    const active = runs.findLast((run) =>
      ["preparing", "starting", "running"].includes(run.status),
    );
    const pendingBackgroundTasks = active
      ? []
      : this.rows(`${T}provider_threads WHERE thread_id = ?1`, id).flatMap(
          (one) => one.pendingBackgroundTasks ?? [],
        );
    return {
      ...thread,
      activeRunId: active?.id ?? null,
      status: runs.at(-1)?.status ?? "idle",
      latestRunPermissionDenied: runs.at(-1)?.permissionDenied === true,
      pendingBackgroundTasks,
      pendingRuntimeRequest:
        this.some(id, "runtimeRequests").findLast((one) => one.status === "pending") ?? null,
    };
  }

  result(id: string, captured: Map<string, any>, commandOutput?: Map<string, any>): any {
    const family = this.family(id);
    const marks = family.map(() => "?").join(",");
    const events = this.db
      .prepare(`SELECT * FROM orchestration_events WHERE stream_id IN (${marks}) ORDER BY sequence`)
      .all(...family) as any[];
    const domainEvents = events.flatMap((row) => {
      const event = {
        ...JSON.parse(row.metadata_json ?? "{}"),
        id: row.event_id,
        type: row.event_type,
        threadId: row.stream_id,
        occurredAt: row.occurred_at,
        payload: JSON.parse(row.payload_json),
      };
      // external: A run that waits for nothing is made and started in one write here, in two there.
      const isStarted = event.type === "run.created" && event.payload.status === "starting";
      return isStarted ? [event, { ...event, type: "run.updated" }] : [event];
    });
    return {
      domainEvents,
      storedEvents: domainEvents.map((event, at) => ({ sequence: at + 1, event })),
      projections: new Map(family.map((one) => [one, this.projection(one)])),
      shellSnapshot: { threads: family.map((one) => this.shell(one)) },
      capturedShellSnapshots: captured,
      commandOutput,
    };
  }
}
