import { defineConfig } from "cf/config";

/** Static files alone: what `src/build.ts` puts in `dist`, with their headers in `dist/_headers`. No code runs for a request. */
export default defineConfig({
  worker: {
    name: "intra-web",
    compatibilityDate: "2026-12-01",
    // An origin of its own, not the site's: what a script of another page there does never reaches this one's key.
    domains: ["my.intra.computer"],
    workersDev: false,
    // Logs would hold addresses of people.
    observability: { enabled: false },
  },
});
