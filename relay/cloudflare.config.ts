import { bindings, defineConfig, exports } from "cf/config";

export default defineConfig({
  worker: {
    name: "intra-relay",
    compatibilityDate: "2026-12-01",
    entrypoint: "src/index.ts",
    domains: ["relay.intra.computer"],
    workersDev: false,
    // Logs would hold addresses of people and the headers that carry tokens.
    observability: { enabled: false },
    // SQLite-backed, so it runs on the free plan too.
    exports: { Session: exports.durableObject({ storage: "sqlite" }) },
    env: {
      SESSIONS: bindings.durableObject({ worker: "intra-relay", exportName: "Session" }),
      // {"<kid>": "<Ed25519 public key, 32 bytes, base64url>"}. Public keys, no secret. Empty refuses everyone.
      KEYS: bindings.text('{"k1":"5BEYBZZOmyw80KJpR1_mkXn1iGTjook5BdNKSvYsVw0"}'),
      // How often one account dials, its computers and phones together: a dial costs more than a message, and no other rate counts it.
      DIALS: bindings.rateLimit({ namespace: "2", simple: { limit: 60, period: 60 } }),
      // Incoming rates. A burst is five seconds' worth.
      CONNECTION_MESSAGES_PER_SECOND: bindings.text("100"),
      CONNECTION_BYTES_PER_SECOND: bindings.text("4194304"),
      SESSION_MESSAGES_PER_SECOND: bindings.text("200"),
      SESSION_BYTES_PER_SECOND: bindings.text("8388608"),
      // 20 GiB, days being UTC's: eight hours of sharp film.
      SESSION_BYTES_PER_DAY: bindings.text("21474836480"),
      QUEUE_SECONDS: bindings.text("3600"),
      // A host pings every 30 seconds; one this long without a ping is taken for gone.
      HOST_SILENCE_SECONDS: bindings.text("90"),
    },
  },
});
