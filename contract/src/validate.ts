import { refName, type Schema } from "./format.ts";

const DATE_TIME = /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)$/;

const kindOf = (value: unknown): string =>
  value === null ? "null" : Array.isArray(value) ? "array" : typeof value;

export const validate = (
  schema: Schema,
  value: unknown,
  types: Readonly<Record<string, Schema>>,
  path = "",
): string[] => {
  const at = path === "" ? "value" : path;
  if (value === null) {
    if (schema.nullable === true || (schema.type === undefined && schema.$ref === undefined))
      return [];
    return [`${at}: is null`];
  }
  if (schema.$ref !== undefined) {
    const target = types[refName(schema.$ref)];
    if (target === undefined) return [`${at}: unknown type ${schema.$ref}`];
    return validate(target, value, types, path);
  }
  switch (schema.type) {
    case "string":
      if (typeof value !== "string") return [`${at}: expected string, got ${kindOf(value)}`];
      if (schema.enum !== undefined && !schema.enum.includes(value))
        return [`${at}: "${value}" is not one of ${schema.enum.join(", ")}`];
      if (schema.format === "date-time" && !DATE_TIME.test(value))
        return [`${at}: "${value}" is not a date-time`];
      return [];
    case "integer":
      return Number.isInteger(value) ? [] : [`${at}: expected integer, got ${kindOf(value)}`];
    case "number":
      return typeof value === "number" ? [] : [`${at}: expected number, got ${kindOf(value)}`];
    case "boolean":
      return typeof value === "boolean" ? [] : [`${at}: expected boolean, got ${kindOf(value)}`];
    case "array": {
      if (!Array.isArray(value)) return [`${at}: expected array, got ${kindOf(value)}`];
      const items = schema.items ?? {};
      return value.flatMap((item, index) => validate(items, item, types, `${path}[${index}]`));
    }
    case "object": {
      if (typeof value !== "object" || Array.isArray(value))
        return [`${at}: expected object, got ${kindOf(value)}`];
      const record = value as Record<string, unknown>;
      const prefix = path === "" ? "" : `${path}.`;
      if (schema.additionalProperties !== undefined) {
        const each = schema.additionalProperties;
        return Object.entries(record).flatMap(([key, item]) =>
          validate(each, item, types, `${prefix}${key}`),
        );
      }
      const properties = schema.properties ?? {};
      const problems: string[] = [];
      for (const key of schema.required ?? []) {
        if (!(key in record)) problems.push(`${prefix}${key}: required`);
      }
      for (const [key, item] of Object.entries(record)) {
        const property = properties[key];
        if (property === undefined) problems.push(`${prefix}${key}: not in the schema`);
        else problems.push(...validate(property, item, types, `${prefix}${key}`));
      }
      return problems;
    }
  }
  return [];
};
