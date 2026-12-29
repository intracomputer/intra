import { refName, type RouteSet, type Schema } from "../format.ts";
import { eventTypeName, header, pascal, routeTypeName } from "./names.ts";

const comment = (text: string | undefined, indent = ""): string =>
  text === undefined ? "" : `${indent}// ${text}\n`;

// external: a set may be hyphenated (browser-native) and a Go package name may not.
const goPackage = (set: string): string => set.replaceAll("-", "");

export const generateGo = (set: RouteSet, source: string): string => {
  const decls: string[] = [];
  const named: string[] = [];
  let usesJson = false;

  const declareEnum = (name: string, schema: Schema): void => {
    const names = (schema.enum ?? []).map((value) => name + pascal(value));
    const width = Math.max(...names.map((constant) => constant.length));
    const values = (schema.enum ?? []).map(
      (value, index) => `\t${names[index]!.padEnd(width)} ${name} = ${JSON.stringify(value)}\n`,
    );
    decls.push(
      `${comment(schema.description)}type ${name} string\n\nconst (\n${values.join("")})\n`,
    );
  };

  const declareStruct = (name: string, schema: Schema): void => {
    const fields = Object.entries(schema.properties ?? {}).map(([key, property]) => {
      const optional = schema.required?.includes(key) !== true;
      const type = fieldType(property, name + pascal(key), optional);
      const tag = optional ? `${key},omitempty` : key;
      return `${comment(property.description, "\t")}\t${pascal(key)} ${type} \`json:"${tag}"\`\n`;
    });
    decls.push(`${comment(schema.description)}type ${name} struct {\n${fields.join("")}}\n`);
    named.push(name);
  };

  const baseType = (schema: Schema, hint: string): string => {
    if (schema.$ref !== undefined) return refName(schema.$ref);
    switch (schema.type) {
      default:
        usesJson = true;
        return "json.RawMessage";
      case "string":
        if (schema.enum === undefined) return "string";
        declareEnum(hint, schema);
        return hint;
      case "integer":
        return "int64";
      case "number":
        return "float64";
      case "boolean":
        return "bool";
      case "array":
        return `[]${baseType(schema.items ?? {}, `${hint}Item`)}`;
      case "object":
        if (schema.additionalProperties !== undefined)
          return `map[string]${baseType(schema.additionalProperties, `${hint}Value`)}`;
        declareStruct(hint, schema);
        return hint;
    }
  };

  const fieldType = (schema: Schema, hint: string, optional: boolean): string => {
    const type = baseType(schema, hint);
    const hasNil = type.startsWith("[]") || type.startsWith("map[") || type === "json.RawMessage";
    return (optional || schema.nullable === true) && !hasNil ? `*${type}` : type;
  };

  const declare = (name: string, schema: Schema): void => {
    const target = schema.$ref !== undefined ? undefined : schema;
    if (target === undefined) {
      decls.push(`${comment(schema.description)}type ${name} = ${refName(schema.$ref!)}\n`);
      named.push(name);
      return;
    }
    if (target.type === "string" && target.enum !== undefined) declareEnum(name, target);
    else if (target.type === "object" && target.additionalProperties === undefined)
      declareStruct(name, target);
    else {
      decls.push(`${comment(schema.description)}type ${name} ${baseType(target, name)}\n`);
      named.push(name);
    }
  };

  for (const [name, schema] of Object.entries(set.types)) declare(name, schema);
  const routeNames: string[] = [];
  for (const route of set.routes) {
    const name = routeTypeName(route);
    routeNames.push(`\t// ${route.description}\n\tRoute${name} = ${JSON.stringify(route.name)}\n`);
    declare(`${name}Input`, route.input);
    declare(`${name}Output`, route.output);
    for (const [event, spec] of Object.entries(route.events ?? {}))
      declare(eventTypeName(route, event), { ...spec.data, description: spec.description });
  }

  const keyWidth = Math.max(...named.map((name) => name.length + 3));
  const factories = named.map(
    (name) =>
      `\t${`${JSON.stringify(name)}:`.padEnd(keyWidth)} func() any { return new(${name}) },\n`,
  );
  return [
    header(source, "//"),
    `\n// Package ${goPackage(set.set)}: ${set.description}\npackage ${goPackage(set.set)}\n`,
    usesJson ? `\nimport "encoding/json"\n` : "",
    `\nconst (\n\tSet     = ${JSON.stringify(set.set)}\n\tVersion = ${JSON.stringify(set.version)}\n)\n`,
    routeNames.length > 0 ? `\nconst (\n${routeNames.join("")})\n` : "",
    ...decls.map((decl) => `\n${decl}`),
    `\n// Types makes a zero value of any named shape of this set, to decode by name.\nvar Types = map[string]func() any{\n${factories.join("")}}\n`,
  ].join("");
};

export const generateGoSets = (names: ReadonlyArray<string>): string => {
  const sorted = [...names].sort();
  const locals = new Map<string, string>();
  const aliased = sorted.map((name) => {
    const local = goPackage(name);
    const other = locals.get(local);
    if (other !== undefined) throw new Error(`sets ${other} and ${name} are one Go package`);
    locals.set(local, name);
    return { name, local };
  });
  const imports = aliased
    .map(({ name, local }) =>
      local === name
        ? `\t"intra/contract/generated/${name}"\n`
        : `\t${local} "intra/contract/generated/${name}"\n`,
    )
    .join("");
  const width = Math.max(...aliased.map(({ local }) => local.length + ".Set:".length));
  const entries = aliased
    .map(({ local }) => `\t${`${local}.Set:`.padEnd(width)} ${local}.Types,\n`)
    .join("");
  return `${header("routes/ and manifest.json", "//")}
// Package sets names every set's generated Go types.
package sets

import (
${imports})

// Types has each set's table of its named shapes, by the set's name.
var Types = map[string]map[string]func() any{
${entries}}
`;
};
