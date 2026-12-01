// Usage: bun scripts/bundle-hashes.ts <entry.ts>...
// Prints each entry's function bundle hashes as JSON, for comparison with the Go CLI's bundler.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { generate } from "../src/generate";

const repo = path.resolve(import.meta.dir, "..");
const out: Record<string, string[]> = {};
for (const relative of process.argv.slice(2)) {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "cg-hash-"));
  try {
    const { config } = await generate({ entry: path.join(repo, relative), configPath: path.join(tmp, "cloudgear.prototxt"), buildDir: path.join(tmp, "build"), project: "oracle", setupEnv: {}, skipBuild: true, localEnvPath: undefined });
    out[relative] = config.function.map((fn) => `${fn.name}:${fn.bundle.sha256}`);
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
  }
}
console.log(JSON.stringify(out));
