import { bindings, defineConfig, triggers } from "cf/config";

export default defineConfig({
  worker: {
    name: "intra-count",
    compatibilityDate: "2026-12-01",
    entrypoint: "src/index.ts",
    domains: ["count.intra.computer"],
    workersDev: false,
    // Logs would hold the addresses of people.
    observability: { enabled: false },
    // Shortly after the day ends, in UTC as every day here.
    triggers: [triggers.scheduled({ schedule: "10 0 * * *" })],
    env: {
      // `cf d1 create --name intra-count` gives the id; `npm run deploy` names it too.
      DB: bindings.d1({ id: "e950afae-c8ca-4e70-a63c-96cb33850179" }),
      // Counts in memory at Cloudflare and stores nothing. An app sends once a day, so a whole office fits.
      LIMIT: bindings.rateLimit({ namespace: "2701", simple: { limit: 20, period: 60 } }),
    },
  },
});
