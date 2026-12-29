import * as NodeChildProcess from "node:child_process";
import * as NodePath from "node:path";

const { execFileSync } = NodeChildProcess;
const { basename } = NodePath;

const git = (args: string[]) =>
  execFileSync("git", args, { encoding: "utf8", cwd: import.meta.dirname })
    .split("\n")
    .filter(Boolean);

const scripts = git(["ls-files", "scripts/*.mjs", "scripts/*.ts"]).filter(
  (file) => !file.includes(".test."),
);
const mentions = git([
  "grep",
  "-oF",
  ...scripts.flatMap((file) => ["-e", basename(file)]),
  "--",
  ".",
  ":!*.md",
  ":!*.json",
  ":!engines",
  "package.json",
  "*/package.json",
]);
const calledScripts = scripts.filter((file) =>
  mentions.some((line) => {
    const [from, name] = line.split(":");
    return from !== file && name === basename(file);
  }),
);

export default {
  workspaces: {
    ".": { entry: [], project: ["*.{js,mjs,ts}"] },
    scripts: {
      entry: calledScripts.map((file) => file.slice("scripts/".length)),
      project: ["**/*.{js,mjs,ts}"],
      ignoreDependencies: ["esbuild"],
    },
  },
};
