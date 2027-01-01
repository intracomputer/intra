import * as NodeFS from "node:fs";
import * as NodePath from "node:path";
import { refName, type Change, type Route, type RouteSet, type Schema } from "./format.ts";
import { validate } from "./validate.ts";

export class ContractError extends Error {
  readonly problems: readonly string[];
  constructor(source: string, problems: readonly string[]) {
    super(`${source} does not load:\n${problems.map((problem) => `  - ${problem}`).join("\n")}`);
    this.problems = problems;
  }
}

const SCHEMA_KEYS = new Set([
  "description",
  "type",
  "properties",
  "required",
  "additionalProperties",
  "items",
  "enum",
  "format",
  "$ref",
  "nullable",
]);
const TYPES = new Set(["object", "array", "string", "integer", "number", "boolean"]);
const ROUTE_NAME = /^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$/;
const EVENT_NAME = /^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)*$/;
const ERROR_NAME = /^[a-z][A-Za-z0-9]*$/;
const TYPE_NAME = /^[A-Z][A-Za-z0-9]*$/;
const VERSION = /^\d+\.\d+\.\d+$/;

const isOneLine = (text: unknown): text is string =>
  typeof text === "string" && text.trim() !== "" && !text.includes("\n");

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

const checkSchema = (
  schema: unknown,
  at: string,
  types: Readonly<Record<string, unknown>>,
  problems: string[],
): void => {
  if (!isRecord(schema)) {
    problems.push(`${at}: a schema must be an object`);
    return;
  }
  for (const key of Object.keys(schema)) {
    if (!SCHEMA_KEYS.has(key))
      problems.push(`${at}: "${key}" is not part of the contract's schema subset`);
  }
  if (schema.description !== undefined && !isOneLine(schema.description))
    problems.push(`${at}: description must be one line`);
  if (schema.$ref !== undefined) {
    if (typeof schema.$ref !== "string" || !(refName(schema.$ref) in types))
      problems.push(`${at}: $ref ${String(schema.$ref)} names no type in this set`);
    if (schema.type !== undefined) problems.push(`${at}: $ref and type together`);
    return;
  }
  if (schema.type === undefined) return;
  if (typeof schema.type !== "string" || !TYPES.has(schema.type)) {
    problems.push(`${at}: type ${JSON.stringify(schema.type)} is not supported`);
    return;
  }
  if (schema.enum !== undefined) {
    if (schema.type !== "string") problems.push(`${at}: enum only on strings`);
    if (
      !Array.isArray(schema.enum) ||
      schema.enum.length === 0 ||
      !schema.enum.every((v) => typeof v === "string")
    )
      problems.push(`${at}: enum must list strings`);
  }
  if (schema.type === "array") {
    if (schema.items === undefined) problems.push(`${at}: array without items`);
    else checkSchema(schema.items, `${at}[]`, types, problems);
  }
  if (schema.type === "object") {
    if (schema.additionalProperties !== undefined) {
      if (schema.properties !== undefined) problems.push(`${at}: a map has no properties`);
      checkSchema(schema.additionalProperties, `${at}{}`, types, problems);
      return;
    }
    const properties = isRecord(schema.properties) ? schema.properties : {};
    if (!isRecord(schema.properties)) problems.push(`${at}: object without properties`);
    for (const [name, property] of Object.entries(properties)) {
      if (!isRecord(property) || !isOneLine(property.description))
        problems.push(`${at}.${name}: missing description`);
      checkSchema(property, `${at}.${name}`, types, problems);
    }
    const required = Array.isArray(schema.required) ? schema.required : [];
    for (const name of required) {
      if (typeof name !== "string" || !(name in properties))
        problems.push(`${at}: required ${String(name)} is not a property`);
    }
    for (const [name, property] of Object.entries(properties)) {
      if (isRecord(property) && property.nullable === true && !required.includes(name))
        problems.push(`${at}.${name}: a property is optional or nullable, not both`);
    }
  }
};

const resolve = (schema: Schema, types: Readonly<Record<string, Schema>>): Schema =>
  schema.$ref === undefined ? schema : (types[refName(schema.$ref)] ?? schema);

const sameShape = (a: Schema, b: Schema): boolean =>
  a.$ref !== undefined
    ? a.$ref === b.$ref
    : JSON.stringify({ ...a, description: "" }) === JSON.stringify({ ...b, description: "" });

const CHANGE_FIELDS: Readonly<Record<Change["op"], readonly (keyof Change)[]>> = {
  upsert: ["list", "row"],
  remove: ["list", "id"],
  append: ["list", "id", "field", "value"],
  set: ["field", "value"],
  merge: [],
  count: ["field"],
};

/** What an op may say beside. */
const CHANGE_MORE: Readonly<Partial<Record<Change["op"], readonly (keyof Change)[]>>> = {
  append: ["at"],
};

const checkChange = (
  change: unknown,
  data: Schema,
  route: Route,
  at: string,
  set: RouteSet,
  problems: string[],
): void => {
  if (!isRecord(change) || typeof change.op !== "string" || !(change.op in CHANGE_FIELDS)) {
    problems.push(`${at}: op is one of ${Object.keys(CHANGE_FIELDS).join(", ")}`);
    return;
  }
  const c = change as unknown as Change;
  const allowed: readonly string[] = [
    "op",
    "key",
    ...CHANGE_FIELDS[c.op],
    ...(CHANGE_MORE[c.op] ?? []),
  ];
  for (const k of Object.keys(change))
    if (!allowed.includes(k)) problems.push(`${at}.${k}: not used by op ${c.op}`);
  for (const k of CHANGE_FIELDS[c.op])
    if (typeof change[k] !== "string") problems.push(`${at}.${k}: required by op ${c.op}`);
  const output = resolve(route.output, set.types).properties ?? {};
  const event = resolve(data, set.types).properties ?? {};
  if (c.list !== undefined && output[c.list]?.type !== "array")
    problems.push(`${at}.list: ${c.list} is not a list in the output`);
  if (c.op === "set" && c.field !== undefined && !(c.field in output))
    problems.push(`${at}.field: ${c.field} is not in the output`);
  if (c.op === "count" && c.field !== undefined && c.field in output)
    problems.push(`${at}.field: ${c.field} is the route's own, a count needs a free name`);
  for (const k of ["row", "id", "value", "at"] as const)
    if (c[k] !== undefined && !(c[k] in event))
      problems.push(`${at}.${k}: ${c[k]} is not in the event`);
};

const checkPoll = (route: Route, at: string, set: RouteSet, problems: string[]): void => {
  const poll: unknown = route.poll;
  if (!isRecord(poll)) {
    problems.push(`${at}.poll: an object`);
    return;
  }
  if (route.events !== undefined) problems.push(`${at}.poll: a polled route does not stream`);
  if (!Number.isInteger(poll.everyMs) || (poll.everyMs as number) <= 0)
    problems.push(`${at}.poll.everyMs: a positive integer`);
  const input = resolve(route.input, set.types).properties ?? {};
  const output = resolve(route.output, set.types).properties ?? {};
  const want: readonly [string, Readonly<Record<string, Schema>>, string][] = [
    ["after", input, "integer"],
    ["next", output, "integer"],
    ["text", output, "string"],
    ["live", output, "boolean"],
  ];
  for (const [k, props, type] of want) {
    const name = poll[k];
    if (typeof name !== "string" || props[name]?.type !== type)
      problems.push(`${at}.poll.${k}: names a ${type} field`);
  }
};

const checkRoute = (route: Route, at: string, set: RouteSet, problems: string[]): void => {
  if (!ROUTE_NAME.test(route.name ?? ""))
    problems.push(`${at}: name must be "<area>.<verb>" in lowercase`);
  if (!isOneLine(route.description)) problems.push(`${at}: missing description`);
  if (!["read", "write", "delete"].includes(route.access))
    problems.push(`${at}: access must be read, write or delete`);
  if (typeof route.agents !== "boolean") problems.push(`${at}: agents must be true or false`);
  if (route.devices !== undefined && typeof route.devices !== "boolean")
    problems.push(`${at}: devices must be true or left out`);
  if (!isOneLine(route.permission)) problems.push(`${at}: missing permission`);
  if (!Number.isInteger(route.budgetMs) || route.budgetMs <= 0)
    problems.push(`${at}: budgetMs must be a positive integer`);
  if (route.hubOnly !== undefined && typeof route.hubOnly !== "boolean")
    problems.push(`${at}: hubOnly must be true or left out`);
  if (route.hubOnly === true && route.agents === true)
    problems.push(`${at}: a hub-only route is not an agent's tool`);
  if (route.atHand !== undefined && (route.atHand !== true || route.agents !== true))
    problems.push(`${at}: atHand must be true on an agent's tool, or left out`);
  if (route.computers !== undefined && (route.computers !== true || route.agents !== true))
    problems.push(`${at}: computers must be true on an agent's tool, or left out`);
  if (route.fenced !== undefined && (!["all", "own"].includes(route.fenced) || !route.agents))
    problems.push(`${at}: fenced must be "all" or "own" on an agent's tool, or left out`);
  for (const side of ["input", "output"] as const) {
    const schema = route[side];
    if (!isRecord(schema) || !isOneLine(schema.description))
      problems.push(`${at}.${side}: missing description`);
    checkSchema(schema, `${at}.${side}`, set.types, problems);
    if (isRecord(schema) && resolve(schema, set.types).type !== "object")
      problems.push(`${at}.${side}: must be an object`);
  }
  if (route.events !== undefined) {
    if (!isRecord(route.events) || Object.keys(route.events).length === 0)
      problems.push(`${at}.events: must name at least one event`);
    for (const [name, event] of Object.entries(route.events ?? {})) {
      if (!EVENT_NAME.test(name))
        problems.push(`${at}.events.${name}: event names are lowercase and dotted`);
      if (!isOneLine(event?.description))
        problems.push(`${at}.events.${name}: missing description`);
      if (!isRecord(event?.data) || !isOneLine(event.data.description))
        problems.push(`${at}.events.${name}.data: missing description`);
      checkSchema(event?.data, `${at}.events.${name}.data`, set.types, problems);
      if (event?.change !== undefined && isRecord(event.data))
        checkChange(event.change, event.data, route, `${at}.events.${name}.change`, set, problems);
    }
  }
  if (route.errors !== undefined) {
    if (!isRecord(route.errors)) {
      problems.push(`${at}.errors: must map error names to payload schemas`);
    } else {
      for (const [name, payload] of Object.entries(route.errors)) {
        if (!ERROR_NAME.test(name))
          problems.push(
            `${at}.errors.${name}: error names are lowercase camelCase such as "invalid" or "noStorage"`,
          );
        if (!isRecord(payload) || !isOneLine(payload.description))
          problems.push(`${at}.errors.${name}: missing description`);
        checkSchema(payload, `${at}.errors.${name}`, set.types, problems);
      }
    }
  }
  if (route.list === true) {
    const input = resolve(route.input, set.types);
    if (input.properties?.watch?.type !== "boolean" || input.required?.includes("watch"))
      problems.push(`${at}: a list route takes an optional boolean "watch"`);
    const output = resolve(route.output, set.types);
    if (output.properties?.sequence?.type !== "integer" || !output.required?.includes("sequence"))
      problems.push(`${at}.output: a list snapshot carries a required integer "sequence"`);
    const snapshot = route.events?.snapshot;
    if (snapshot === undefined || !sameShape(snapshot.data, route.output))
      problems.push(`${at}.events: a list route streams "snapshot" with the output's shape first`);
    for (const [name, event] of Object.entries(route.events ?? {})) {
      if (name === "snapshot" || !isRecord(event?.data)) continue;
      const data = resolve(event.data, set.types);
      if (data.properties?.sequence?.type !== "integer" || !data.required?.includes("sequence"))
        problems.push(`${at}.events.${name}: a change carries a required integer "sequence"`);
    }
  } else if (route.list !== undefined) {
    problems.push(`${at}: list is true or left out`);
  }
  if (route.poll !== undefined) checkPoll(route, at, set, problems);
  if (!isRecord(route.example)) {
    problems.push(`${at}: missing example`);
    return;
  }
  if (problems.length > 0) return;
  for (const problem of validate(route.input, route.example.input, set.types))
    problems.push(`${at}.example.input: ${problem}`);
  for (const problem of validate(route.output, route.example.output, set.types))
    problems.push(`${at}.example.output: ${problem}`);
  for (const [index, item] of (route.example.events ?? []).entries()) {
    const event = route.events?.[item.event];
    if (event === undefined)
      problems.push(`${at}.example.events[${index}]: no event "${item.event}"`);
    else
      for (const problem of validate(event.data, item.data, set.types))
        problems.push(`${at}.example.events[${index}]: ${problem}`);
  }
};

const checkHeader = (set: RouteSet, problems: string[]): void => {
  if (typeof set.set !== "string" || !/^[a-z][a-z0-9-]*$/.test(set.set))
    problems.push(`set: a lowercase name, hyphens allowed between its parts`);
  if (typeof set.version !== "string" || !VERSION.test(set.version))
    problems.push(`version: must be major.minor.patch`);
  if (!isOneLine(set.description)) problems.push(`description: missing`);
};

const checkTypes = (set: RouteSet, problems: string[]): void => {
  const types = isRecord(set.types) ? set.types : {};
  for (const [name, schema] of Object.entries(types)) {
    if (!TYPE_NAME.test(name)) problems.push(`types.${name}: type names are PascalCase`);
    if (!isRecord(schema) || !isOneLine(schema.description))
      problems.push(`types.${name}: missing description`);
    checkSchema(schema, `types.${name}`, types, problems);
  }
};

export const checkRouteSet = (raw: unknown, source = "route set"): RouteSet => {
  const problems: string[] = [];
  if (!isRecord(raw)) throw new ContractError(source, ["a route set must be an object"]);
  const set = raw as unknown as RouteSet;
  checkHeader(set, problems);
  checkTypes(set, problems);
  if (!Array.isArray(set.routes) || set.routes.length === 0)
    problems.push(`routes: at least one route`);
  const names = new Set<string>();
  for (const [index, entry] of (Array.isArray(set.routes)
    ? (set.routes as unknown[])
    : []
  ).entries()) {
    if (!isRecord(entry)) {
      problems.push(`routes[${index}]: a route must be an object`);
      continue;
    }
    const route = entry as unknown as Route;
    const at = typeof route.name === "string" ? route.name : `routes[${index}]`;
    if (names.has(at)) problems.push(`${at}: name used twice`);
    names.add(at);
    checkRoute(route, at, set, problems);
  }
  if (problems.length > 0) throw new ContractError(source, problems);
  return set;
};

export const loadRouteSet = (file: string): RouteSet =>
  checkRouteSet(JSON.parse(NodeFS.readFileSync(file, "utf8")) as unknown, file);

export const derivedVersion = (files: readonly { name: string; bytes: Buffer }[]): string => {
  let hash = 0xcbf29ce484222325n;
  for (const file of files) {
    for (const byte of Buffer.concat([
      Buffer.from(file.name),
      Buffer.from([0]),
      file.bytes,
      Buffer.from([0]),
    ])) {
      hash ^= BigInt(byte);
      hash = (hash * 0x100000001b3n) & 0xffffffffffffffffn;
    }
  }
  return `0.${(hash % 100000000n).toString()}.0`;
};

const parseJsonFile = (file: string): unknown => {
  try {
    return JSON.parse(NodeFS.readFileSync(file, "utf8")) as unknown;
  } catch (error) {
    throw new ContractError(file, [error instanceof Error ? error.message : String(error)]);
  }
};

export const loadRouteSetDir = (dir: string): RouteSet => {
  const names = NodeFS.readdirSync(dir)
    .filter((name) => name.endsWith(".json"))
    .sort();
  const problems: string[] = [];
  if (!names.includes("set.json"))
    problems.push(`${dir}: no set.json (the set's header and types)`);
  const headerFile = NodePath.join(dir, "set.json");
  const header = names.includes("set.json") ? parseJsonFile(headerFile) : {};
  if (!isRecord(header)) problems.push(`${headerFile}: a route set header must be an object`);
  const head = isRecord(header) ? header : {};
  if ("version" in head)
    problems.push(
      `${headerFile}: version is derived from the set's files — remove it, never hand-bump it`,
    );
  if ("routes" in head)
    problems.push(`${headerFile}: routes belong in one <route>.json file each, not in set.json`);
  const folder = NodePath.basename(dir);
  if (typeof head.set === "string" && head.set !== folder)
    problems.push(`${headerFile}: set is ${head.set}, but its folder is ${folder}`);
  const files = names.map((name) => ({
    name,
    bytes: NodeFS.readFileSync(NodePath.join(dir, name)),
  }));
  const routes: unknown[] = [];
  const routeFiles = new Map<string, string>();
  for (const name of names) {
    if (name === "set.json") continue;
    const file = NodePath.join(dir, name);
    const route = parseJsonFile(file);
    if (!isRecord(route) || typeof route.name !== "string") {
      problems.push(`${file}: a route file is one route object with a name`);
      continue;
    }
    if (name !== `${route.name}.json`)
      problems.push(`${file}: holds route ${route.name}; rename the file to ${route.name}.json`);
    const prev = routeFiles.get(route.name);
    if (prev !== undefined) problems.push(`${file}: route ${route.name} is also in ${prev}`);
    routeFiles.set(route.name, file);
    routes.push(route);
  }
  if (problems.length > 0) throw new ContractError(dir, problems);
  // What must be read first is written once, in set.json's `lead`: it opens the instructions and every route marked `lead`.
  const lead = typeof head.lead === "string" ? head.lead : undefined;
  const open = (text: unknown) => [lead, text].join(" ");
  for (const route of routes as Record<string, unknown>[]) {
    if (route.lead !== true) continue;
    delete route.lead;
    route.description = open(route.description);
    // An agent's client cuts a longer one, and what stands at its end is never read.
    if (String(route.description).length > 2048)
      problems.push(`${dir}: ${String(route.name)}: with the lead it is over 2048 letters`);
  }
  if (problems.length > 0) throw new ContractError(dir, problems);
  const raw = {
    set: head.set,
    description: head.description,
    ...(typeof head.instructions === "string"
      ? { instructions: lead === undefined ? head.instructions : open(head.instructions) }
      : {}),
    ...(head.webText === true ? { webText: true } : {}),
    types: head.types,
    version: derivedVersion(files),
    routes,
  };
  try {
    return checkRouteSet(raw, dir);
  } catch (error) {
    if (!(error instanceof ContractError)) throw error;
    const named = error.problems.map((problem) => {
      for (const [routeName, file] of routeFiles) {
        if (
          problem === routeName ||
          problem.startsWith(`${routeName}:`) ||
          problem.startsWith(`${routeName}.`)
        )
          return `${file}: ${problem}`;
      }
      if (
        problem.startsWith("types.") ||
        problem.startsWith("set:") ||
        problem.startsWith("description:")
      )
        return `${headerFile}: ${problem}`;
      return `${dir}: ${problem}`;
    });
    throw new ContractError(dir, named);
  }
};

export const loadTypes = (file: string): RouteSet => {
  const raw = JSON.parse(NodeFS.readFileSync(file, "utf8")) as unknown;
  if (!isRecord(raw) || raw.routes !== undefined)
    throw new ContractError(file, ["a types file is an object with no routes"]);
  const set = { ...raw, routes: [] } as unknown as RouteSet;
  const problems: string[] = [];
  checkHeader(set, problems);
  checkTypes(set, problems);
  if (problems.length > 0) throw new ContractError(file, problems);
  return set;
};
