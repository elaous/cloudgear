// Records state files as `serializeState` writes them, and what `parseState` says about others, for the Go store.
// Usage: bun scripts/oracle-state.ts <out-dir>
import fs from "node:fs";
import path from "node:path";
import { parseState, serializeState, type State } from "../src/deploy/state";

const out = process.argv[2];
if (!out) throw new Error("usage: bun scripts/oracle-state.ts <out-dir>");

const entry = (type: string, name: string, extra: Record<string, unknown> = {}) => ({
  kind: type.startsWith("@") && /Lambda|Function/.test(type) ? ("function" as const) : ("resource" as const),
  type,
  name,
  physical_name: `p-${name}`,
  spec: { physical_name: `p-${name}`, region: "" },
  outputs: { arn: `arn:aws:s3:::p-${name}` },
  ...extra,
});
const states: Record<string, State> = {
  "empty": { version: 1, project: "p", provider: "aws", entries: {} },
  "resources": {
    version: 1,
    project: "p",
    provider: "aws",
    entries: {
      "@aws.S3.b": entry("@aws.S3", "b"),
      "@aws.S3.a": entry("@aws.S3", "a", { imported: true, deps: [] }),
    },
  },
  "function": {
    version: 1,
    project: "p",
    provider: "aws",
    entries: {
      "@aws.Lambda.f": entry("@aws.Lambda", "f", {
        spec: {
          memory_mb: 256,
          timeout_s: 10,
          ratio: 0.5,
          big: 1e21,
          code: { sha256: "ab", paths: ["a", "b"], none: [], empty: {} },
          flags: [true, false, null],
          env: { "10": "ten", "2": "two", B: "b", A: "é \"\\\n\t\u0001" },
          incomplete: true,
        },
        outputs: { arn: "x", url: "https://example.com/∑" },
        deps: ["@aws.S3.b", "@aws.S3.a"],
      }),
    },
  },
};
const cases: Record<string, string> = {
  "wrong-version": `{"version":2,"project":"p","provider":"aws","entries":{}}`,
  "no-version": `{"project":"p","provider":"aws","entries":{}}`,
  "other-project": `{"version":1,"project":"q","provider":"aws","entries":{}}`,
  "other-provider": `{"version":1,"project":"p","provider":"gcp","entries":{}}`,
};

fs.rmSync(out, { recursive: true, force: true });
fs.mkdirSync(out, { recursive: true });
for (const [name, state] of Object.entries(states)) fs.writeFileSync(path.join(out, `${name}.json`), serializeState(state));
for (const [name, text] of Object.entries(cases)) {
  fs.writeFileSync(path.join(out, `${name}.json`), text);
  let result = "ok";
  try {
    parseState(text, "state.json", "p", "aws");
  } catch (err) {
    result = `error: ${(err as Error).message}`;
  }
  fs.writeFileSync(path.join(out, `${name}.result`), `${result}\n`);
}
console.log(`${Object.keys(states).length + Object.keys(cases).length} files`);
