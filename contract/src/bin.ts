import * as NodeFS from "node:fs";
import { generateAll } from "./gen/index.ts";
import { runConformance } from "./conformance.ts";
import { ContractError, loadRouteSet, loadRouteSetDir } from "./load.ts";

const usage = `contract gen [--check]                  generate contract/generated from contract/routes; --check fails when one is stale
contract conform --base <url>              check a providers plug-in against the providers API
contract check <routes.json|set-dir>...    check route sets: a plug-in's routes.json or a hub set folder`;

const flag = (args: string[], name: string): string | undefined => {
  const index = args.indexOf(`--${name}`);
  if (index === -1) return undefined;
  const value = args[index + 1];
  args.splice(index, 2);
  return value;
};

const main = async (argv: string[]): Promise<number> => {
  const [command, ...args] = argv;
  if (command === "gen") {
    const check = args.includes("--check");
    let result: ReturnType<typeof generateAll>;
    try {
      result = generateAll(check);
    } catch (error) {
      if (!(error instanceof ContractError)) throw error;
      console.error(error.message);
      return 1;
    }
    for (const path of result.written) console.log(`wrote ${path}`);
    for (const path of result.stale) console.error(`stale ${path}`);
    if (result.stale.length > 0) console.error("run: node contract/src/bin.ts gen");
    return result.stale.length > 0 ? 1 : 0;
  }
  if (command === "check" && args.length > 0) {
    let failed = 0;
    for (const file of args) {
      try {
        if (NodeFS.statSync(file).isDirectory()) loadRouteSetDir(file);
        else loadRouteSet(file);
        console.log(`ok ${file}`);
      } catch (error) {
        if (!(error instanceof ContractError)) throw error;
        console.error(error.message);
        failed += 1;
      }
    }
    return failed > 0 ? 1 : 0;
  }
  if (command === "conform") {
    const base = flag(args, "base");
    if (base === undefined) {
      console.error("--base <url> is required");
      return 2;
    }
    const report = await runConformance(base, (line) => console.log(line));
    return report.passed ? 0 : 1;
  }
  console.error(usage);
  return 2;
};

process.exitCode = await main(process.argv.slice(2));
