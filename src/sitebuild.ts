import { spawnSync } from "node:child_process";

export function runSiteBuild(command: string, cwd: string, env: Record<string, string | undefined> = process.env): void {
  console.error(`cloudgear: building site: ${command}`);
  const result = spawnSync(command, { shell: true, cwd, stdio: ["ignore", process.stderr, process.stderr], env: Object.fromEntries(Object.entries(env).filter((e): e is [string, string] => e[1] !== undefined)) });
  if (result.error) throw new Error(`site build could not start: ${command}: ${result.error.message}`);
  if (result.status !== 0) throw new Error(`site build failed (${result.signal ? `signal ${result.signal}` : `exit ${result.status}`}): ${command}`);
}
