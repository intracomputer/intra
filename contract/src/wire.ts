export type CallId = number | string;

export interface RpcRequest {
  readonly jsonrpc: "2.0";
  readonly id: CallId;
  readonly method: string;
  readonly params: unknown;
}

export interface RpcError {
  readonly code: number;
  readonly message: string;
  readonly data?: unknown;
}

export interface RpcResponse {
  readonly jsonrpc: "2.0";
  readonly id: CallId | null;
  readonly result?: unknown;
  readonly error?: RpcError;
}

export interface RpcEvent {
  readonly jsonrpc: "2.0";
  readonly method: "event";
  readonly params: { readonly call: CallId; readonly event: string; readonly data: unknown };
}

export const RPC_ERRORS = {
  parse: -32700,
  invalidRequest: -32600,
  methodNotFound: -32601,
  invalidParams: -32602,
  internal: -32603,
} as const;

export const NDJSON = "application/x-ndjson";

export interface ReceivedEvent {
  readonly event: string;
  readonly data: unknown;
  readonly atMs: number;
}

export interface CallResult {
  readonly result?: unknown;
  readonly error?: RpcError;
  readonly stopped: boolean;
  readonly events: readonly ReceivedEvent[];
  readonly firstMs: number;
  readonly totalMs: number;
  readonly malformed: readonly string[];
}

let nextId = 1;

export interface CallOptions {
  readonly onEvent?: (event: ReceivedEvent) => boolean | void;
  readonly timeoutMs?: number;
}

export const callRoute = async (
  base: string,
  method: string,
  params: unknown,
  { onEvent, timeoutMs }: CallOptions = {},
): Promise<CallResult> => {
  const id = nextId++;
  const started = performance.now();
  const elapsed = () => performance.now() - started;
  const abort = new AbortController();
  const events: ReceivedEvent[] = [];
  const malformed: string[] = [];
  let firstMs: number | undefined;
  const request: RpcRequest = { jsonrpc: "2.0", id, method, params };
  const timer = timeoutMs === undefined ? undefined : setTimeout(() => abort.abort(), timeoutMs);
  const finish = (answer: RpcResponse | undefined, stopped: boolean): CallResult => {
    clearTimeout(timer);
    return {
      ...(answer?.result !== undefined ? { result: answer.result } : {}),
      ...(answer?.error !== undefined ? { error: answer.error } : {}),
      stopped,
      events,
      firstMs: firstMs ?? elapsed(),
      totalMs: elapsed(),
      malformed,
    };
  };
  let response: Response;
  try {
    response = await fetch(`${base.replace(/\/$/, "")}/rpc`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(request),
      signal: abort.signal,
    });
  } catch (cause) {
    if (abort.signal.aborted) return finish(undefined, true);
    throw cause;
  }
  if (!(response.headers.get("content-type") ?? "").startsWith(NDJSON)) {
    let text: string;
    try {
      text = await response.text();
    } catch {
      return finish(undefined, true);
    }
    try {
      return finish(JSON.parse(text) as RpcResponse, false);
    } catch {
      malformed.push(text.slice(0, 200));
      return finish(undefined, false);
    }
  }
  const reader = response.body!.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  for (;;) {
    let chunk: ReadableStreamReadResult<Uint8Array>;
    try {
      chunk = await reader.read();
    } catch {
      return finish(undefined, true);
    }
    if (chunk.done) return finish(undefined, false);
    buffer += decoder.decode(chunk.value, { stream: true });
    let newline = buffer.indexOf("\n");
    while (newline !== -1) {
      const line = buffer.slice(0, newline).trim();
      buffer = buffer.slice(newline + 1);
      newline = buffer.indexOf("\n");
      if (line === "") continue;
      let message: RpcEvent | RpcResponse;
      try {
        message = JSON.parse(line) as RpcEvent | RpcResponse;
      } catch {
        malformed.push(line.slice(0, 200));
        continue;
      }
      if ("method" in message && message.method === "event") {
        firstMs ??= elapsed();
        const event = { event: message.params.event, data: message.params.data, atMs: elapsed() };
        events.push(event);
        if (onEvent?.(event) === false) {
          abort.abort();
          return finish(undefined, true);
        }
      } else if ("id" in message && message.id === id) {
        firstMs ??= elapsed();
        abort.abort();
        return finish(message, false);
      } else {
        malformed.push(line.slice(0, 200));
      }
    }
  }
};
