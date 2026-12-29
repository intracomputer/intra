import type { Route } from "../format.ts";

const words = (text: string): string[] => text.split(/[^A-Za-z0-9]+/).filter((word) => word !== "");

export const pascal = (text: string): string =>
  words(text)
    .map((word) => word[0]!.toUpperCase() + word.slice(1))
    .join("");

export const routeTypeName = (route: Route): string => pascal(route.name);

export const eventTypeName = (route: Route, event: string): string =>
  routeTypeName(route) + pascal(event);

export const header = (source: string, comment: string): string =>
  `${comment} Generated from contract/${source} by contract/src/bin.ts gen. Do not edit.\n`;
