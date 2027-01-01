import { bindings, defineConfig } from "cf/config";

export default defineConfig({
  worker: {
    name: "intra-accounts",
    compatibilityDate: "2026-12-01",
    // Better Auth keeps the request's context in node:async_hooks.
    compatibilityFlags: ["nodejs_compat"],
    entrypoint: "src/index.ts",
    domains: ["accounts.intra.computer"],
    workersDev: false,
    // Logs would hold addresses of people and the headers that carry credentials.
    observability: { enabled: false },
    env: {
      // `cf d1 create --name intra-accounts` gives the id; `npm run deploy` names it too.
      DB: bindings.d1({ id: "f94d8a6f-16aa-4a21-baae-b3225711dd74" }),
      // More than anybody needs, and more than any limit of ours. The number is only this account's name for it.
      FLOOD: bindings.rateLimit({ namespace: "1", simple: { limit: 600, period: 60 } }),
      // Where this Worker answers, with no slash at the end. Passkeys and OAuth callbacks are bound to it.
      BASE_URL: bindings.text("https://accounts.intra.computer"),
      // The page a phone opens (web/).
      WEB_URL: bindings.text("https://my.intra.computer"),
      DEVICE_CODE_SECONDS: bindings.text("600"),
      DEVICE_POLL_SECONDS: bindings.text("5"),
    },
  },
});
