import { refName, streams, type Route, type RouteSet, type Schema } from "../format.ts";

const toJsonSchema = (schema: Schema, set: RouteSet): Record<string, unknown> => {
  if (schema.$ref !== undefined) {
    const target = toJsonSchema(set.types[refName(schema.$ref)] ?? {}, set);
    if (schema.nullable === true && typeof target.type === "string") {
      target.type = [target.type, "null"];
    }
    const description = schema.description ?? target.description;
    return description === undefined ? target : { ...target, description };
  }
  const out: Record<string, unknown> = {};
  if (schema.description !== undefined) out.description = schema.description;
  if (schema.type !== undefined)
    out.type = schema.nullable === true ? [schema.type, "null"] : schema.type;
  if (schema.enum !== undefined)
    out.enum = schema.nullable === true ? [...schema.enum, null] : schema.enum;
  if (schema.format !== undefined) out.format = schema.format;
  if (schema.items !== undefined) out.items = toJsonSchema(schema.items, set);
  if (schema.type === "object") {
    if (schema.additionalProperties !== undefined) {
      out.additionalProperties = toJsonSchema(schema.additionalProperties, set);
    } else {
      out.properties = Object.fromEntries(
        Object.entries(schema.properties ?? {}).map(([name, property]) => [
          name,
          toJsonSchema(property, set),
        ]),
      );
      out.required = schema.required ?? [];
      out.additionalProperties = false;
    }
  }
  return out;
};

const access = (route: Route): string =>
  `${route.access}${route.agents ? ", agents may call" : ""}${route.devices ? ", a paired device may call" : ""}, needs ${route.permission}, budget ${route.budgetMs} ms`;

/** The field `computer`, written once for every route an agent may call on another computer. */
const withComputer = (input: Record<string, unknown>): Record<string, unknown> => ({
  ...input,
  properties: {
    computer: {
      description:
        "A computer of the account to do it on, by its name or id from computers.list; left out: this one.",
      type: "string",
    },
    ...(input.properties as Record<string, unknown> | undefined),
  },
});

export const generateCatalogue = (set: RouteSet): unknown => ({
  set: set.set,
  version: set.version,
  description: set.description,
  ...(set.instructions === undefined ? {} : { instructions: set.instructions }),
  ...(set.webText === true ? { webText: true } : {}),
  routes: set.routes.map((route) => ({
    name: route.name,
    description: route.description,
    access: route.access,
    agents: route.agents,
    ...(route.devices === true ? { devices: true } : {}),
    ...(route.hubOnly === true ? { hubOnly: true } : {}),
    ...(route.atHand === true ? { atHand: true } : {}),
    ...(route.computers === true ? { computers: true } : {}),
    ...(route.fenced ? { fenced: route.fenced } : {}),
    permission: route.permission,
    budgetMs: route.budgetMs,
    list: route.list === true,
    streams: streams(route),
    ...(route.poll ? { poll: route.poll } : {}),
    input:
      route.computers === true
        ? withComputer(toJsonSchema(route.input, set))
        : toJsonSchema(route.input, set),
    output: toJsonSchema(route.output, set),
    events: Object.fromEntries(
      Object.entries(route.events ?? {}).map(([name, spec]) => [
        name,
        {
          description: spec.description,
          ...(spec.change ? { change: spec.change } : {}),
          data: toJsonSchema(spec.data, set),
        },
      ]),
    ),
    errors: Object.fromEntries(
      Object.entries(route.errors ?? {}).map(([name, payload]) => [
        name,
        { description: payload.description, payload: toJsonSchema(payload, set) },
      ]),
    ),
    example: route.example,
  })),
});

export const generateCatalogueMarkdown = (set: RouteSet): string => {
  const out = [
    `# ${set.set} ${set.version}\n\n${set.description}\n\n| Route | What it does | Access | Agents | Devices | Budget |\n|---|---|---|---|---|---|\n`,
  ];
  for (const route of set.routes)
    out.push(
      `| \`${route.name}\` | ${route.description} | ${route.access} | ${route.agents ? "yes" : "no"} | ${route.devices ? "yes" : "no"} | ${route.budgetMs} ms |\n`,
    );
  for (const route of set.routes) {
    out.push(`\n## \`${route.name}\`\n\n${route.description}\n\n${access(route)}.\n`);
    const fields = (schema: Schema): string => {
      const target =
        schema.$ref !== undefined ? (set.types[refName(schema.$ref)] ?? schema) : schema;
      return Object.entries(target.properties ?? {})
        .map(([name, property]) => {
          const required = target.required?.includes(name) === true ? "" : " (optional)";
          return `- \`${name}\`${required}: ${property.description ?? ""}\n`;
        })
        .join("");
    };
    out.push(
      `\nInput:\n\n${fields(route.input) || "- nothing\n"}\nOutput:\n\n${fields(route.output) || "- nothing\n"}`,
    );
    if (route.events !== undefined) {
      out.push(`\nEvents:\n\n`);
      for (const [name, spec] of Object.entries(route.events))
        out.push(`- \`${name}\`: ${spec.description}\n`);
    }
    out.push(`\nExample:\n\n\`\`\`json\n${JSON.stringify(route.example, null, 2)}\n\`\`\`\n`);
  }
  return out.join("");
};
