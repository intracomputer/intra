// `node test/made-up.js <port>`: the numbers page with made-up numbers, to look at. Prints the owner's link.
import { aNumber, count } from "./harness.js";

let seed = 7;
const chance = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
const pick = (all) => all[Math.floor(chance() * all.length)];
const w = await count({ port: Number(process.argv[2]) });
const rows = [];
for (let first = 58; first >= 0; first--)
  for (let i = 0; i < 2 + (58 - first) * 0.12 + chance() * 3; i++) {
    const [number, stays, chip] = [
      aNumber(),
      chance() < 0.45,
      pick(["M1", "M2", "M3", "M3", "M4", "M4", "M5"]),
    ];
    const [macos, late, agents] = [
      pick(["27.0", "27.0", "27.1", "26.4"]),
      chance() < 0.3,
      chance(),
    ];
    for (let ago = first; ago >= 0; ago--) {
      if (ago !== first && chance() > (stays ? 0.62 : 0.06)) continue;
      const version = ago > 40 ? "0.1.3" : ago > 18 || late ? "0.1.4" : "0.1.5";
      const agent = chance() < agents;
      rows.push([number, ago, { version, macos, chip, agent, browser: !agent || chance() < 0.75 }]);
    }
  }
await w.seed(rows);
console.log(`http://127.0.0.1:${process.argv[2]}/#${w.key}`);
