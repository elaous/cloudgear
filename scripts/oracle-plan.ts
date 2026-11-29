// Records what `desiredEntries` and `plan` make of every recorded config, against an empty state and against
// states derived from the config, for the Go planner to match.
// Usage: bun scripts/oracle-plan.ts <out-dir>
import fs from "node:fs";
import path from "node:path";
import { decodeConfig } from "../src/config/schema";
import { desiredEntries, formatPlan, plan } from "../src/deploy/plan";
import { serializeState, stateKey, type State, type StateEntry } from "../src/deploy/state";

const out = process.argv[2];
if (!out) throw new Error("usage: bun scripts/oracle-plan.ts <out-dir>");
const repo = path.resolve(import.meta.dir, "..");
const goldens = path.join(repo, "tests/oracle");

const files: string[] = [];
const walk = (dir: string) => {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) walk(full);
    else if (entry.name.endsWith(".prototxt")) files.push(full);
  }
};
walk(goldens);
files.sort();

const summary = (actions: ReturnType<typeof plan>) => actions.map((a) => ({ op: a.op, key: a.key, kind: a.kind, changes: a.changes }));
const emptyState = (project: string, provider: string): State => ({ version: 1, project, provider, entries: {} });

fs.rmSync(out, { recursive: true, force: true });
let count = 0;
for (const file of files) {
  const relative = path.relative(goldens, file);
  const target = path.join(out, relative.replace(/\.prototxt$/, ""));
  fs.mkdirSync(target, { recursive: true });
  const record = (name: string, value: unknown) => fs.writeFileSync(path.join(target, name), `${JSON.stringify(value, null, 2)}\n`);
  // The recorded configs mask content hashes; any valid hash will do.
  const config = decodeConfig(fs.readFileSync(file, "utf8").replaceAll("<hash>", "0".repeat(64)));
  const empty = emptyState(config.project, config.provider);
  try {
    const desired = desiredEntries(config, empty);
    record("desired.json", desired.map(({ source: _source, ...entry }) => entry));
    const actions = plan(config, empty);
    record("empty.json", { actions: summary(actions), text: formatPlan(actions) });

    // The state a successful apply of this config leaves behind.
    const applied = emptyState(config.project, config.provider);
    for (const entry of desired.filter((d) => !d.dry)) {
      applied.entries[stateKey(entry)] = {
        kind: entry.kind,
        type: entry.type,
        name: entry.name,
        physical_name: entry.physical_name,
        spec: JSON.parse(JSON.stringify(entry.spec)),
        outputs: { id: `${entry.name}-id` },
        deps: entry.deps,
      };
    }
    const settled = plan(config, applied);
    record("applied.json", { actions: summary(settled), text: formatPlan(settled) });

    // Drift: a missing entry, a changed physical name, a changed function, a stray entry and a stray imported one.
    const drifted: State = JSON.parse(JSON.stringify(applied));
    const keys = Object.keys(drifted.entries);
    const stray = (name: string, imported: boolean): StateEntry => ({ kind: "resource", type: "@aws.S3", name, physical_name: name, ...(imported ? { imported: true } : {}), spec: {}, outputs: {}, deps: [] });
    if (keys.length) delete drifted.entries[keys[keys.length - 1]!];
    const resource = keys.map((k) => drifted.entries[k]).find((e) => e?.kind === "resource");
    if (resource) resource.physical_name = `${resource.physical_name}-old`;
    const fn = keys.map((k) => drifted.entries[k]).find((e) => e?.kind === "function");
    if (fn) fn.spec = { ...fn.spec, memory_mb: 1, env: { OLD: "x" } };
    drifted.entries[stateKey({ type: "@aws.S3", name: "stray-one" })] = stray("stray-one", false);
    drifted.entries[stateKey({ type: "@aws.S3", name: "stray-two" })] = stray("stray-two", true);
    record("drifted-state.json", JSON.parse(serializeState(drifted)));
    const changed = plan(config, drifted);
    record("drifted.json", { actions: summary(changed), text: formatPlan(changed) });
  } catch (err) {
    record("error.json", { error: (err as Error).message });
  }
  count++;
}
console.log(`${count} configs`);
