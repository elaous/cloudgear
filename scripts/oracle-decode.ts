// Records what `decodeConfig` makes of hand-written configs, valid and invalid, for the Go reader to match.
// Usage: bun scripts/oracle-decode.ts <out-dir>
import fs from "node:fs";
import path from "node:path";
import { decodeConfig } from "../src/config/schema";

const out = process.argv[2];
if (!out) throw new Error("usage: bun scripts/oracle-decode.ts <out-dir>");

const base = `project: "p"\nprovider: "aws"\n`;
const fn = (extra = "", bundle = `bundle { path: "b/index.mjs" sha256: "ab" }`) =>
  `function { name: "f" type: "@aws.Lambda" physical_name: "p-f" runtime: "nodejs22.x" source { file: "a.ts" export: "f" } ${bundle} ${extra} }\n`;
const secret = (extra: string) => `function { name: "f" type: "@aws.Lambda" physical_name: "p-f" runtime: "r" source { file: "a.ts" export: "f" } bundle { path: "x" sha256: "y" } secret { ${extra} } }\n`;
const origin = (id: string, behavior: string) => `cdn { provider: "aws" domain: "d" bucket: "b" attached { id: "${id}" origin: "{\\"Id\\":\\"${id}\\"}" ${behavior} } }\n`;

const cases: Record<string, string> = {
  "minimal": base,
  "defaults": base + fn(),
  "missing-project": `provider: "aws"\n`,
  "project-number": `project: 5\nprovider: "aws"\n`,
  "duplicate-scalar": `project: "p"\nproject: "q"\nprovider: "aws"\n`,
  "duplicate-nested": base + `function { name: "f" name: "g" }\n`,
  "unterminated": base + `function {\n`,
  "bad-bucket": base + `resource { name: "r" type: "@aws.S3" physical_name: "Bad_Name" }\n`,
  "good-bucket": base + `resource { name: "r" type: "@aws.S3" physical_name: "good-name" dry: true source: "x:1" }\n`,
  "architecture-bad": base + fn(`architecture: "ppc"`),
  "handler-without-archive": base + fn(`handler: "main"`),
  "archive-without-handler": base + fn("", `bundle { path: "b.zip" sha256: "ab" archive: true }`),
  "archive-include": base + fn(`handler: "main" include: "x"`, `bundle { path: "b.zip" sha256: "ab" archive: true }`),
  "archive-ok": base + fn(`handler: "main" architecture: "arm64"`, `bundle { path: "b.zip" sha256: "ab" archive: true }`),
  "secret-ok": base + secret(`path: "/a/b" name: "n" env: "E" region: "eu-west-1" all: true`),
  "secret-service": base + secret(`path: "/a/b" service: "vault"`),
  "secret-path": base + secret(`path: "a/b"`),
  "secret-path-all": base + secret(`path: "/a/b/*"`),
  "secret-path-dots": base + secret(`path: "/a/.."`),
  "secret-name": base + secret(`path: "/a" name: "bad name"`),
  "secret-region": base + secret(`path: "/a" region: "mars"`),
  "options-order": base + `resource { name: "r" type: "@aws.S3" physical_name: "abc" options { key: "b" value: "1" } options { key: "a" value: "2" } options { key: "b" value: "3" } }\n`,
  "env-forms": base + fn(`env { key: "A" value: "1" } env { key: "B" value_from: "r" output: "arn" } env { key: "C" }`),
  "routes-permissions": base + fn(`route { method: "GET" path: "/x" } permission { resource: "r" action: "s3:Get" action: "s3:Put" }`),
  "numbers": base + fn(`memory_mb: 512 timeout_s: 30 reserved_concurrency: 2`),
  "certificate": base + `certificate { domain: "x.example.com" dns { provider: "cloudflare" domain: "example.com" zone: "z" token { path: "/t" } } usage: cdn }\n`,
  "certificate-usage-other": base + `certificate { domain: "x" dns { provider: "p" domain: "d" zone: "z" } usage: other }\n`,
  "api": base + `api { provider: "aws" domain: "api.example.com" via: cloudfront method_routing: true }\n`,
  "authenticated-none": base + `authenticated: none\ninvoker: "a"\ninvoker: "b"\nregion: "eu-west-1"\n`,
  "attached-ok": base + origin("o", `behavior { path_pattern: "/x" behavior: "{\\"PathPattern\\":\\"/x\\",\\"TargetOriginId\\":\\"o\\"}" position: 1 }`),
  "attached-other-id": base + `cdn { provider: "aws" domain: "d" bucket: "b" attached { id: "o" origin: "{\\"Id\\":\\"z\\"}" } }\n`,
  "attached-not-object": base + `cdn { provider: "aws" domain: "d" bucket: "b" attached { id: "o" origin: "[1]" } }\n`,
  "attached-pattern": base + origin("o", `behavior { path_pattern: "/x" behavior: "{\\"PathPattern\\":\\"/y\\",\\"TargetOriginId\\":\\"o\\"}" }`),
  "attached-target": base + origin("o", `behavior { path_pattern: "/x" behavior: "{\\"PathPattern\\":\\"/x\\",\\"TargetOriginId\\":\\"z\\"}" }`),
  "falsy-region": base + `region: 0\n` + `resource { name: "r" type: "@aws.S3" physical_name: "abc" region: false }\n`,
  "falsy-architecture": base + fn(`architecture: 0`),
  "falsy-handler": base + fn(`handler: 0`),
  "falsy-output": base + fn(`env { key: "A" value_from: "r" output: 0 }`),
  "scalar-api": base + `api: "x"\n`,
  "scalar-token": base + `certificate { domain: "x" dns { provider: "p" domain: "d" zone: "z" token: "x" } }\n`,
  "scalar-source": base + `function { name: "f" type: "t" physical_name: "p" runtime: "r" source: "x" }\n`,
  "error-order-function": base + fn(`options { value: "v" } route { path: "/" }`),
  "error-order-bundle": base + `function { name: "f" type: "t" physical_name: "p" runtime: "r" source { file: "a" export: "b" } route { path: "/" } bundle { sha256: "x" } }\n`,
  "error-order-certificate": base + `certificate { domain: "x" dns { provider: "p" domain: "d" zone: "z" token { path: "bad" } } options { value: "v" } }\n`,
  "big-numbers": base + fn(`env { key: "A" value: 1e21 } env { key: "B" value: 1e-7 } env { key: "C" value: -0 } env { key: "D" value: 0.50 }`),
  "interleaved-duplicate": `project: "p"\nproject: "q"\nx: {\n`,
  "bom-and-nbsp": `\uFEFFproject: "p"\u00a0provider: "aws"\n`,
  "unicode-character": base + `é: 1\n`,
  "comments-and-lists": `# c\nproject: "p"\nprovider: "aws"\ninvoker: ["a", "b"]\n`,
};

fs.rmSync(out, { recursive: true, force: true });
fs.mkdirSync(out, { recursive: true });
for (const [name, text] of Object.entries(cases)) {
  fs.writeFileSync(path.join(out, `${name}.prototxt`), text);
  let result: string;
  try {
    decodeConfig(text);
    result = "ok";
  } catch (err) {
    result = `error: ${(err as Error).message}`;
  }
  fs.writeFileSync(path.join(out, `${name}.result`), `${result}\n`);
}
console.log(`${Object.keys(cases).length} cases`);
