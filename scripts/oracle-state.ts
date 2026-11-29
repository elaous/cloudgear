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
const entryJson = `"@aws.S3.a":{"kind":"resource","type":"@aws.S3","name":"a","physical_name":"p-a","spec":{},"outputs":{}}`;
const cases: Record<string, string> = {
  "version-float": `{"version":1.0,"project":"p","provider":"aws","entries":{}}`,
  "version-array": `{"version":[2,null,"x"],"project":"p","provider":"aws","entries":{}}`,
  "version-object": `{"version":{},"project":"p","provider":"aws","entries":{}}`,
  "version-number": `{"version":2.50,"project":"p","provider":"aws","entries":{}}`,
  "odd-root-order": `{"entries":{${entryJson}},"extra":[1,2],"provider":"aws","version":1,"project":"p"}`,
  "odd-numbers": `{"version":1,"project":"p","provider":"aws","entries":{"x":{"kind":"resource","type":"t","name":"x","physical_name":"x","spec":{"a":1.0,"b":1e2,"c":-0,"d":12345678901234567890,"e":1E21,"f":0.50,"g":1e-7},"outputs":{}}}}`,
  "odd-entry-fields": `{"version":1,"project":"p","provider":"aws","entries":{"x":{"kind":5,"type":"t","name":"x","imported":false,"physical_name":"x","spec":null,"outputs":[1],"deps":["a",7],"zzz":{"k":1},"imported2":true}}}`,
  "imported-before-spec": `{"version":1,"project":"p","provider":"aws","entries":{"x":{"kind":"resource","type":"t","name":"x","physical_name":"x","imported":true,"spec":{"physical_name":"x"},"outputs":{},"deps":[]}}}`,
  "integer-keys": `{"version":1,"project":"p","provider":"aws","entries":{"x":{"kind":"resource","type":"t","name":"x","physical_name":"x","spec":{"b":1,"10":2,"2":3,"a":{"7":1,"3":2}},"outputs":{}}}}`,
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
  if (result === "ok") fs.writeFileSync(path.join(out, `${name}.roundtrip`), serializeState(parseState(text, "state.json", "p", "aws")));
}
console.log(`${Object.keys(states).length + Object.keys(cases).length} files`);
