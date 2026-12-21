import path from "node:path";
import { expect, test } from "bun:test";

const entry = `
import { env } from "@cloudgear/core";
import { DNS } from "@cloudgear/dns";
import { BlobStore } from "@cloudgear/blob";
import { Cert, CDN } from "@cloudgear/cdn";
import { SecretStore } from "@cloudgear/secrets";
import { FunctionRouter, VercelResponse } from "@cloudgear/functions";
export { env, DNS, BlobStore, Cert, CDN, SecretStore, FunctionRouter, VercelResponse };
`;

test("the runtime packages bundle for a browser without Node modules", async () => {
  const dir = path.join(import.meta.dir, "..");
  const file = path.join(dir, "zz-browser-entry.ts");
  await Bun.write(file, entry);
  try {
    const result = await Bun.build({ entrypoints: [file], target: "browser", format: "esm", throw: false });
    expect(result.success).toBe(true);
    const code = await result.outputs[0]!.text();
    expect(code).not.toMatch(/from\s*["']node:/);
    expect(code).not.toMatch(/require\(["'](?:node:)?(?:fs|path|crypto|stream|url)["']\)/);
    expect(code).not.toContain("@aws-sdk");
  } finally {
    await Bun.file(file).delete();
  }
});
