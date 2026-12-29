import { refName, streams, type RouteSet, type Schema } from "../format.ts";
import { eventTypeName, header, pascal, routeTypeName } from "./names.ts";

const doc = (text: string | undefined, indent: string): string =>
  text === undefined ? "" : `${indent}/** ${text} */\n`;

const typeOf = (schema: Schema, indent: string): string => {
  const base = ((): string => {
    if (schema.$ref !== undefined) return refName(schema.$ref);
    switch (schema.type) {
      default:
        return "unknown";
      case "string":
        return schema.enum?.map((value) => JSON.stringify(value)).join(" | ") ?? "string";
      case "integer":
      case "number":
        return "number";
      case "boolean":
        return "boolean";
      case "array": {
        const item = typeOf(schema.items ?? {}, indent);
        return /[ |]/.test(item) && !item.startsWith("{") ? `(${item})[]` : `${item}[]`;
      }
      case "object":
        if (schema.additionalProperties !== undefined)
          return `Record<string, ${typeOf(schema.additionalProperties, indent)}>`;
        return objectBody(schema, indent);
    }
  })();
  return schema.nullable === true ? `${base} | null` : base;
};

const objectBody = (schema: Schema, indent: string): string => {
  const entries = Object.entries(schema.properties ?? {});
  if (entries.length === 0) return "Record<string, never>";
  const inner = `${indent}  `;
  const lines = entries.map(([name, property]) => {
    const optional = schema.required?.includes(name) === true ? "" : "?";
    return `${doc(property.description, inner)}${inner}${name}${optional}: ${typeOf(property, inner)};\n`;
  });
  return `{\n${lines.join("")}${indent}}`;
};

const declare = (name: string, schema: Schema): string => {
  const body = typeOf(schema, "");
  const keyword =
    body.startsWith("{") && schema.nullable !== true
      ? `export interface ${name} `
      : `export type ${name} = `;
  return `${doc(schema.description, "")}${keyword}${body}${keyword.startsWith("export type") ? ";" : ""}\n`;
};

export const generateTypeScript = (set: RouteSet, source: string): string => {
  const out: string[] = [header(source, "//")];
  out.push(
    `\nexport const SET = ${JSON.stringify(set.set)};\nexport const VERSION = ${JSON.stringify(set.version)};\n`,
  );
  out.push(`\nexport interface RouteError { code: string; message: string; payload?: unknown }\n`);
  for (const [name, schema] of Object.entries(set.types)) out.push(`\n${declare(name, schema)}`);
  for (const route of set.routes) {
    const name = routeTypeName(route);
    out.push(`\n// ${route.name}: ${route.description}\n`);
    out.push(`\n${declare(`${name}Input`, route.input)}`);
    out.push(`\n${declare(`${name}Output`, route.output)}`);
    if (route.events !== undefined) {
      for (const [event, spec] of Object.entries(route.events))
        out.push(
          `\n${declare(eventTypeName(route, event), { ...spec.data, description: spec.description })}`,
        );
      const members = Object.keys(route.events).map(
        (event) => `  | { event: ${JSON.stringify(event)}; data: ${eventTypeName(route, event)} }`,
      );
      out.push(`\nexport type ${name}Event =\n${members.join("\n")};\n`);
    }
    if (route.errors !== undefined) {
      const errors = Object.entries(route.errors);
      for (const [error, payload] of errors) {
        out.push(`\n${declare(`${name}${pascal(error)}Payload`, payload)}`);
      }
      const members = errors.map(
        ([error]) =>
          `  | { code: ${JSON.stringify(error)}; message: string; payload: ${name}${pascal(error)}Payload }`,
      );
      out.push(`\nexport type ${name}Error =\n${members.join("\n")};\n`);
    }
  }
  if (set.routes.length === 0) return out.join("");
  out.push("\nexport interface Routes {\n");
  for (const route of set.routes) {
    const name = routeTypeName(route);
    const event = streams(route) ? `${name}Event` : "never";
    const error = route.errors !== undefined ? `${name}Error` : "RouteError";
    out.push(
      `  ${JSON.stringify(route.name)}: { input: ${name}Input; output: ${name}Output; error: ${error}; event: ${event} };\n`,
    );
  }
  out.push("}\n\nexport const ROUTES = {\n");
  for (const route of set.routes) {
    const meta = {
      access: route.access,
      agents: route.agents,
      permission: route.permission,
      budgetMs: route.budgetMs,
      list: route.list === true,
      streams: streams(route),
    };
    out.push(
      `  ${JSON.stringify(route.name)}: ${JSON.stringify(meta).replaceAll(",", ", ").replaceAll(":", ": ")},\n`,
    );
  }
  out.push("} as const;\n");
  return out.join("");
};
