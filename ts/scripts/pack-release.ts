#!/usr/bin/env bun
// Usage: bun ts/scripts/pack-release.ts <version> <out-dir> [base-url]
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const [version, outDir, baseUrlArg] = process.argv.slice(2);
if (!version || !/^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(version) || !outDir) {
  console.error("usage: pack-release.ts <X.Y.Z> <out-dir> [base-url]");
  process.exit(2);
}
const baseUrl = (
  baseUrlArg ?? `https://github.com/elaous/cloudgear/releases/download/v${version}`
).replace(/\/+$/, "");

const root = path.resolve(import.meta.dir, "../..");
const packagesDir = path.join(root, "ts/packages");
const assetName = (name: string) => `${name.replace("@", "").replace("/", "-")}-${version}.tgz`;

interface Manifest {
  name: string;
  version: string;
  dependencies?: Record<string, string>;
}
const manifests = fs
  .readdirSync(packagesDir, { withFileTypes: true })
  .filter((entry) => entry.isDirectory() && fs.existsSync(path.join(packagesDir, entry.name, "package.json")))
  .map((entry) => ({
    dir: path.join(packagesDir, entry.name),
    manifest: JSON.parse(fs.readFileSync(path.join(packagesDir, entry.name, "package.json"), "utf8")) as Manifest,
  }));
const workspaceNames = new Set(manifests.map((m) => m.manifest.name));

function run(cmd: string[], cwd: string) {
  const result = Bun.spawnSync(cmd, { cwd, stdout: "pipe", stderr: "pipe" });
  if (result.exitCode !== 0) {
    throw new Error(`${cmd.join(" ")} failed in ${cwd}\n${result.stderr.toString()}`);
  }
}

fs.mkdirSync(outDir, { recursive: true });
const scratch = fs.mkdtempSync(path.join(os.tmpdir(), "cloudgear-pack-"));
try {
  for (const { dir, manifest } of manifests) {
    const packed = path.join(scratch, "packed", manifest.name.replace("/", "-"));
    fs.mkdirSync(packed, { recursive: true });
    run(["bun", "pm", "pack", "--destination", packed], dir);
    const [tarball] = fs.readdirSync(packed);
    if (!tarball) throw new Error(`bun pm pack produced nothing for ${manifest.name}`);

    const unpacked = path.join(scratch, "unpacked", manifest.name.replace("/", "-"));
    fs.mkdirSync(unpacked, { recursive: true });
    run(["tar", "-xzf", path.join(packed, tarball), "-C", unpacked], scratch);

    const manifestPath = path.join(unpacked, "package", "package.json");
    const rewritten = JSON.parse(fs.readFileSync(manifestPath, "utf8")) as Manifest;
    rewritten.version = version;
    for (const dep of Object.keys(rewritten.dependencies ?? {})) {
      if (workspaceNames.has(dep)) rewritten.dependencies![dep] = `${baseUrl}/${assetName(dep)}`;
    }
    fs.writeFileSync(manifestPath, `${JSON.stringify(rewritten, null, 2)}\n`);

    const target = path.resolve(outDir, assetName(manifest.name));
    run(["tar", "-czf", target, "-C", unpacked, "package"], scratch);
    console.log(target);
  }
} finally {
  fs.rmSync(scratch, { recursive: true, force: true });
}
