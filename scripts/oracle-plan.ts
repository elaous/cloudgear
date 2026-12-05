// Records what `desiredEntries` and `plan` make of the recorded configs and of synthetic ones, against states
// derived from each config, for the Go planner to match.
// Usage: bun scripts/oracle-plan.ts <out-dir>
import fs from "node:fs";
import path from "node:path";
import { decodeConfig, encodeConfig, type CloudgearConfig } from "../src/config/schema";
import { desiredEntries, formatPlan, plan, type PlannedAction } from "../src/deploy/plan";
import { formatPermissions } from "../src/permissions";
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

const clone = <T>(value: T): T => JSON.parse(JSON.stringify(value));
const summary = (actions: PlannedAction[]) => actions.map((a) => ({ op: a.op, key: a.key, kind: a.kind, changes: a.changes }));
const emptyState = (config: CloudgearConfig): State => ({ version: 1, project: config.project, provider: config.provider, entries: {} });
const stray = (name: string, imported: boolean): StateEntry => ({ kind: "resource", type: "@aws.S3", name, physical_name: name, ...(imported ? { imported: true } : {}), spec: {}, outputs: {}, deps: [] });

// The state a successful apply of the config leaves behind.
function appliedState(config: CloudgearConfig, desired: ReturnType<typeof desiredEntries>): State {
  const state = emptyState(config);
  for (const entry of desired.filter((d) => !d.dry)) {
    state.entries[stateKey(entry)] = {
      kind: entry.kind,
      type: entry.type,
      name: entry.name,
      physical_name: entry.physical_name,
      spec: clone(entry.spec),
      outputs: { id: `${entry.name}-id` },
      deps: entry.deps,
    };
  }
  return state;
}

type Scenario = (state: State) => State | undefined;
const entriesOf = (state: State, kind?: "resource" | "function") => Object.values(state.entries).filter((e) => !kind || e.kind === kind);

// Each scenario edits a copy of the applied state; one that finds nothing to edit is skipped.
const scenarios: Record<string, Scenario> = {
  drifted: (state) => {
    const keys = Object.keys(state.entries);
    if (keys.length) delete state.entries[keys[keys.length - 1]!];
    const resource = entriesOf(state, "resource")[0];
    if (resource) resource.physical_name = `${resource.physical_name}-old`;
    const fn = entriesOf(state, "function")[0];
    if (fn) fn.spec = { ...fn.spec, memory_mb: 1, env: { OLD: "x" } };
    state.entries[stateKey({ type: "@aws.S3", name: "stray-one" })] = stray("stray-one", false);
    state.entries[stateKey({ type: "@aws.S3", name: "stray-two" })] = stray("stray-two", true);
    return state;
  },
  // Every entry adopted: noop, with the imported physical names carried into dependants' specs.
  imported: (state) => {
    for (const entry of entriesOf(state)) {
      entry.imported = true;
      entry.physical_name = `${entry.physical_name}-imported`;
    }
    return state;
  },
  incomplete: (state) => {
    const fns = entriesOf(state, "function");
    for (const f of fns) f.spec = { ...f.spec, incomplete: true };
    return fns.length ? state : undefined;
  },
  "changed-code": (state) => {
    const fns = entriesOf(state, "function");
    for (const f of fns) f.spec = { ...f.spec, code: "other", architecture: "arm64" };
    return fns.length ? state : undefined;
  },
  "changed-permissions": (state) => {
    const fns = entriesOf(state, "function");
    for (const f of fns) f.spec = { ...f.spec, permissions: [], secrets: [{ x: 1 }], policies: [] };
    return fns.length ? state : undefined;
  },
  "changed-auth": (state) => {
    const fns = entriesOf(state, "function");
    for (const f of fns) f.spec = { ...f.spec, auth: f.spec.auth === "none" ? "iam" : "none", scheduled_only: true };
    return fns.length ? state : undefined;
  },
  "changed-invokers": (state) => {
    const fns = entriesOf(state, "function");
    for (const f of fns) f.spec = { ...f.spec, invokers: ["someone"] };
    return fns.length ? state : undefined;
  },
  "changed-spec": (state) => {
    const others = entriesOf(state, "resource");
    for (const r of others) r.spec = { ...r.spec, extra: 1 };
    return others.length ? state : undefined;
  },
  "replaced-resources": (state) => {
    const rs = entriesOf(state, "resource");
    for (const r of rs) r.physical_name = `${r.physical_name}-old`;
    return rs.length ? state : undefined;
  },
  "replaced-functions": (state) => {
    const fns = entriesOf(state, "function");
    for (const f of fns) f.physical_name = `${f.physical_name}-old`;
    return fns.length ? state : undefined;
  },
  // Dependants exist but what they need does not.
  "missing-resources": (state) => {
    const keys = Object.keys(state.entries).filter((k) => state.entries[k]!.kind === "resource");
    for (const k of keys) delete state.entries[k];
    return keys.length ? state : undefined;
  },
  "missing-functions": (state) => {
    const keys = Object.keys(state.entries).filter((k) => state.entries[k]!.kind === "function");
    for (const k of keys) delete state.entries[k];
    return keys.length ? state : undefined;
  },
};

// Plans against a config with nothing declared, so every entry of the state is removed.
const removals: Record<string, (state: State) => State> = {
  emptied: (state) => state,
  "emptied-imported": (state) => {
    for (const e of entriesOf(state)) e.imported = true;
    return state;
  },
  "emptied-without-deps": (state) => {
    for (const e of entriesOf(state)) delete e.deps;
    return state;
  },
};

let thrown = 0;

function run(target: string, config: CloudgearConfig, wide: boolean, expectError: boolean) {
  fs.mkdirSync(target, { recursive: true });
  const write = (name: string, value: unknown) => fs.writeFileSync(path.join(target, name), `${JSON.stringify(value, null, 2)}\n`);
  const empty = emptyState(config);
  let desired: ReturnType<typeof desiredEntries>;
  try {
    desired = desiredEntries(config, empty);
    write("desired.json", desired.map(({ source: _source, ...entry }) => entry));
    const actions = plan(config, empty);
    write("empty.json", { actions: summary(actions), text: formatPlan(actions), permissions: formatPermissions(actions) });
  } catch (err) {
    if (!expectError) throw new Error(`${path.relative(repo, target)}: ${(err as Error).message}`);
    write("error.json", { error: (err as Error).message });
    thrown++;
    return;
  }
  if (expectError) throw new Error(`${path.relative(repo, target)} was meant to fail`);
  const applied = appliedState(config, desired);
  const settled = plan(config, applied);
  write("applied.json", { actions: summary(settled), text: formatPlan(settled), permissions: formatPermissions(settled) });
  for (const [name, edit] of Object.entries(scenarios)) {
    if (!wide && name !== "drifted") continue;
    const state = edit(clone(applied));
    if (!state) continue;
    write(`${name}-state.json`, JSON.parse(serializeState(state)));
    const actions = plan(config, state);
    write(`${name}.json`, { actions: summary(actions), text: formatPlan(actions), permissions: formatPermissions(actions) });
  }
  if (!wide) return;
  const nothing: CloudgearConfig = { ...clone(config), resource: [], function: [], certificate: [], cdn: [], api: undefined };
  for (const [name, edit] of Object.entries(removals)) {
    const state = edit(clone(applied));
    if (!Object.keys(state.entries).length) continue;
    write(`${name}-state.json`, JSON.parse(serializeState(state)));
    const actions = plan(nothing, state);
    write(`${name}.json`, { actions: summary(actions), text: formatPlan(actions), permissions: formatPermissions(actions) });
  }
}

fs.rmSync(out, { recursive: true, force: true });
// The extra scenarios run on configs that add an entry-type combination, to keep the recording small.
const seen = new Set<string>();
const base = { config: undefined as CloudgearConfig | undefined };
for (const file of files) {
  const relative = path.relative(goldens, file);
  // The recorded configs mask content hashes; any valid hash will do.
  const config = decodeConfig(fs.readFileSync(file, "utf8").replaceAll("<hash>", "0".repeat(64)));
  const desired = desiredEntries(config, emptyState(config));
  const signature = [...new Set(desired.map((d) => d.type))].sort().join(",");
  const wide = !seen.has(signature);
  seen.add(signature);
  if (relative === "examples/router-app/main.ts.prototxt") base.config = config;
  run(path.join(out, relative.replace(/\.prototxt$/, "")), config, wide, false);
}

// Synthetic configs: sort orders that differ between locale and byte order, and configs the planner rejects.
const synthetic = (name: string, edit: (config: CloudgearConfig) => void, expectError: boolean) => {
  const config = clone(base.config!);
  edit(config);
  const target = path.join(out, "synthetic", name);
  fs.mkdirSync(target, { recursive: true });
  fs.writeFileSync(path.join(target, "config.prototxt"), encodeConfig(config));
  run(target, decodeConfig(encodeConfig(config)), true, expectError);
};
const mixed = ["B", "a", "_x", "Z", "é", "a-b", "a_b", "A", "ab", "aB", "10", "9", "a b", "Ab", "ä"];
const safe = mixed.filter((name) => /^[A-Za-z0-9_.-]+$/.test(name));
const dns = { provider: "route53", domain: "example.com", zone: "Z1" };
const cdnCertificate = { provider: "aws", domain: "cdn.example.com", dns, usage: "cdn" as const, region: "us-east-1" };

synthetic("collate-invokers", (c) => {
  c.invoker = mixed;
}, false);
synthetic("collate-policies", (c) => {
  c.function[0]!.policy = mixed.map((name) => ({ name, document: "{}" }));
}, false);
synthetic("collate-secrets", (c) => {
  c.function[0]!.secret = safe.map((name) => ({ provider: "aws", service: "ssm", path: `/app/${name}`, name: "", env: `E_${name.replace(/\W/g, "_")}` }));
}, false);
synthetic("collate-query", (c) => {
  c.function[0]!.query_schedule = [{ cron: "*/5 * * * *", query: Object.fromEntries(mixed.map((k) => [k, "v"])) }];
}, false);
synthetic("unknown-env-resource", (c) => {
  c.function[0]!.env.push({ key: "X", value_from: "nope" });
}, true);
synthetic("unknown-permission-resource", (c) => {
  c.function[0]!.permission.push({ resource: "nope", path: "", action: ["s3:GetObject"] });
}, true);
synthetic("unknown-event-bus", (c) => {
  c.function[0]!.event = [{ bus: "nope", type: "x" }];
}, true);
synthetic("cdn-without-certificate", (c) => {
  c.cdn = [{ provider: "aws", domain: "cdn.example.com", bucket: c.resource[0]!.name, path: "" }];
}, true);
synthetic("cdn-undeclared-bucket", (c) => {
  c.certificate = [cdnCertificate];
  c.cdn = [{ provider: "aws", domain: "cdn.example.com", bucket: "nope", path: "" }];
}, true);
synthetic("cdn-wrong-certificate-region", (c) => {
  c.certificate = [{ ...cdnCertificate, region: "eu-west-1" }];
  c.cdn = [{ provider: "aws", domain: "cdn.example.com", bucket: c.resource[1]!.name, path: "" }];
}, true);
synthetic("api-with-method-routing", (c) => {
  c.certificate = [{ provider: "aws", domain: "api.example.com", dns, usage: "api" as const, region: c.region }];
  c.api = { provider: "aws", domain: "api.example.com", method_routing: true };
}, false);
console.log(`${files.length} configs, ${thrown} synthetic errors, ${seen.size} signatures`);
