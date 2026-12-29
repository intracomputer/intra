const PROVIDER_ENV_PREFIXES = ["ANTHROPIC_", "CLAUDE_", "CODEX_", "OPENAI_"];
const GIT_REPOSITORY_ENV = [
  "GIT_DIR",
  "GIT_WORK_TREE",
  "GIT_COMMON_DIR",
  "GIT_INDEX_FILE",
  "GIT_OBJECT_DIRECTORY",
  "GIT_ALTERNATE_OBJECT_DIRECTORIES",
];

for (const name of Object.keys(process.env)) {
  const provider =
    process.env.INTRA_TEST_KEEP_PROVIDER_ENV !== "1" &&
    PROVIDER_ENV_PREFIXES.some((prefix) => name.startsWith(prefix));
  if (provider || GIT_REPOSITORY_ENV.includes(name)) delete process.env[name];
}
