type JsonValue =
  | null
  | boolean
  | number
  | string
  | readonly JsonValue[]
  | { readonly [key: string]: JsonValue };

export interface Schema {
  readonly description?: string;
  readonly type?: "object" | "array" | "string" | "integer" | "number" | "boolean";
  readonly properties?: Readonly<Record<string, Schema>>;
  readonly required?: readonly string[];
  readonly additionalProperties?: Schema;
  readonly items?: Schema;
  readonly enum?: readonly string[];
  readonly format?: "date-time";
  readonly $ref?: string;
  readonly nullable?: boolean;
}

type Access = "read" | "write" | "delete";

export interface Change {
  readonly op: "upsert" | "remove" | "append" | "set" | "merge" | "count";
  readonly list?: string;
  readonly key?: string;
  readonly row?: string;
  readonly id?: string;
  readonly field?: string;
  readonly value?: string;
  readonly at?: string;
}

interface Poll {
  readonly after: string;
  readonly next: string;
  readonly text: string;
  readonly live: string;
  readonly everyMs: number;
}

interface EventSpec {
  readonly description: string;
  readonly change?: Change;
  readonly data: Schema;
}

type RouteErrorSpec = Schema;

interface Example {
  readonly input: JsonValue;
  readonly output: JsonValue;
  readonly events?: readonly { readonly event: string; readonly data: JsonValue }[];
}

export interface Route {
  readonly name: string;
  readonly description: string;
  readonly access: Access;
  readonly agents: boolean;
  readonly devices?: boolean;
  readonly permission: string;
  readonly budgetMs: number;
  readonly hubOnly?: boolean;
  readonly atHand?: boolean;
  /** An agent may call it on another computer of the account, by the field `computer`. */
  readonly computers?: boolean;
  /**
   * What the hub refuses a chat that came from another computer and has less than full access: "all" of it, or all
   * but what names the chat's own `threadId`.
   */
  readonly fenced?: "all" | "own";
  readonly list?: boolean;
  readonly poll?: Poll;
  readonly input: Schema;
  readonly output: Schema;
  readonly events?: Readonly<Record<string, EventSpec>>;
  readonly errors?: Readonly<Record<string, RouteErrorSpec>>;
  readonly example: Example;
}

export interface RouteSet {
  readonly set: string;
  readonly version: string;
  readonly description: string;
  readonly instructions?: string;
  readonly webText?: boolean;
  readonly types: Readonly<Record<string, Schema>>;
  readonly routes: readonly Route[];
}

export const refName = (ref: string): string => ref.replace(/^#\/types\//, "");

export const streams = (route: Route): boolean => route.events !== undefined;
