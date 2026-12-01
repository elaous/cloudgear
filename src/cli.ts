#!/usr/bin/env bun
import { assertS3BucketName } from "@cloudgear/blob";
import fs from "node:fs";
import path from "node:path";
import { parseArgs } from "node:util";
import { CloudFrontClient } from "@aws-sdk/client-cloudfront";
import { debug, errorSummary, isDebug } from "@cloudgear/debug";
import { createDnsDriver, type DnsProvider } from "@cloudgear/dns";
import { decodeConfig, type CloudgearConfig, type FunctionSpec } from "./config/schema";
import { apply, endpointsFrom, hasEndpoints, providersNeeded, type Drivers } from "./deploy/apply";
import { awsDrivers } from "./deploy/aws";
import { gcpDrivers } from "./deploy/gcp";
import { invalidateGcpCdn } from "./deploy/gcp/cdn";
import { httpFor } from "./deploy/gcp/http";
import type { StorageLike } from "./deploy/gcp/storage";
import { neonApiKey, neonDrivers } from "./deploy/neon";
import { invalidateDistribution } from "./deploy/aws/cloudfront";
import { formatPlan, hasChanges, plan, type PlannedAction } from "./deploy/plan";
import { withSiteChanges } from "./deploy/site-plan";
import { formatPermissions } from "./permissions";
import { stateKey, type State } from "./deploy/state";
import { ask, assertNoUnpushedLocalState, assertNoUnsavedState, createStateStore, holdLock, preserveOnFailure, stateLocation, type LockHandle, type StateStore } from "./deploy/state-store";
import { stateCommand } from "./statecmd";
import { INCLUDED_DIR, hashContents, includedPath } from "./build/bundle";
import { generate } from "./generate";
import { baseTags, type Tags } from "./deploy/aws/tags";
import pkg from "../package.json";
import { adoptByArn, adoptEntries, typeOfArn } from "./deploy/adopt";
import { parseArn } from "./deploy/aws/arn";
import { planPolicyFiles, writePolicyFiles } from "./policyfiles";
import { pickDistribution, siteDistributions } from "./cdnselect";
import { checkEnvironment } from "./envcheck";
import { formatMissingEnv, missingEnv } from "./envreport";
import { syncAttached } from "./attached";
import { isBlobType } from "./providers";
import { dumpDistributions } from "./dumpdistributions";
import { checkDns, formatDnsCheck, systemLookup } from "./dnscheck";
import { checkEnvFileIgnored, parseEnvFile, readSecretRef, secretStatus, setSecrets } from "./secrets";

const USAGE = `Usage: cloudgear <command> [options]

Commands:
  generate <entry.ts>          Analyze the app and write cloudgear.prototxt + function bundles
  plan                         Show what apply would change
  check-dns                    Check public DNS for what apply would create (apply runs it first)
  apply [--auto-approve]       Create, update and delete cloud resources to match the config
  import <name> [physical-id]  Adopt an existing bucket, function, certificate, distribution or schedule into state
  import <type> <name>         The same, when several things share a name (for example @aws.Certificate www.example.com)
  import --all                 Adopt everything planned that already exists; the rest is created by apply
  dump-distributions [domain...] [--dir <dir>] [--all]
                               Write each distribution's live CloudFront config as JSON (default: the config's CDNs)
  invalidate [path...] [--domain <cdn>]  Clear a CDN's cache (default: everything)
  destroy [--auto-approve]     Delete every managed resource (imported buckets are only forgotten; a database, image repository or stream is refused unless it was applied with allowDestroy)
  secrets set [NAME] [--from-envfile <file>] [--path <path>] [--all]
                               Store the secrets the app declares (NAME reads its value from stdin)
  secrets list                 Show which declared secrets are stored; values are never printed
  state pull                   Download the remote state.json and endpoints.json into .cloudgear/
  state push [--force]         Upload the local .cloudgear/state.json; refuses to replace remote state without --force
  state unlock --force         Remove a stale lock left by a run that died (prints who held it)
  state show                   Print the remote location, entry count, version (ETag) and lock holder

Options:
  --config <file>    Config file (default: cloudgear.prototxt)
  --project <name>   Project name used to prefix function names (generate only)
  --invoker <arn>    IAM role/user ARN or account id allowed to call the functions; trusted to assert
                     caller identities, not just to call (generate only, repeatable)
  --reserved-concurrency <n>  Cap each function's concurrent executions (generate only)
  --state <url>      Keep state in S3: s3://<bucket>/<prefix>[?region=<region>] (default: $CLOUDGEAR_STATE,
                     then .cloudgear/state.json); apply, destroy, import and state push take a lock
  --force            Overwrite existing remote state (state push), remove the lock (state unlock)
  --from <file>      Push this state file instead of .cloudgear/state.json (state push)
  --ignore-unsaved   Go on although .cloudgear/state.json.unsaved.* files hold state that was never stored
  --allow-empty-remote  Apply, destroy or import against an empty remote although a local state has entries
  --region <region>  Cloud region (default: $AWS_REGION / $AWS_DEFAULT_REGION)
  --env <name>       Environment tag for created resources, e.g. prod (apply only)
  --author <name>    Author tag (default: git user.name, then $USER) (apply only)
  --tag <key=value>  Extra tag on created resources, repeatable (apply only)
  --dir <dir>        Where dump-distributions writes, relative to the current directory (default: .cloudgear/distributions)
  --domain <domain>  Which CDN to invalidate when the app has several
  --write-policies <dir>  Also write the IAM policies of imported functions' roles there as JSON (import only)
  --arn <arn>        Import exactly this certificate, distribution, function, rule or bucket (import only)
  --skip-dns-check   Deploy even if the DNS check finds a conflict or an undelegated zone (apply only)
  --dns-server <ip>  Resolver for the DNS check (default: the system's)
  --skip-env-check   Deploy even if secrets are not stored (apply only)
  --permissions      Also list the access each function gets, as a change from the state (plan, apply, destroy)
  --local-env <file>  Dotenv file generate adds the variables the functions read to (default: local.env beside the config; a relative path starts at the current directory)
  --no-local-env     Leave the local dotenv file alone (generate only)
  --no-build         Do not run site build commands (generate only)
  --allow-missing-env  Generate even if the code reads variables nothing provides (generate only)
  --from-envfile <file>  Dotenv file to load secrets from (secrets set); it MUST be git-ignored
  --allow-unignored  Load an env file git does not ignore (secrets set)
  --env-file <file>  Dotenv file whose values setup.ts reads through process.env (generate); the shell wins
  --path <path>      Restrict secrets set to one declared path
  --all              Also store undeclared names from the env file under the path (secrets set)
`;

function printPermissions(actions: PlannedAction[]): void {
  const text = formatPermissions(actions);
  if (text) console.log(`\n${text}`);
}

function reportAttached(sync: ReturnType<typeof syncAttached>): void {
  for (const message of sync.written) console.log(`cloudgear: ${message}`);
  for (const problem of sync.problems) console.warn(`warning: ${problem}`);
}

function fakeDrivers(): boolean {
  return ["CLOUDGEAR_DNS_DRIVER", "CLOUDGEAR_CERT_DRIVER", "CLOUDGEAR_CDN_DRIVER"].some((name) => process.env[name]);
}

const CLI_OPTIONS = {
  config: { type: "string", default: "cloudgear.prototxt" },
  project: { type: "string" },
  invoker: { type: "string", multiple: true },
  "reserved-concurrency": { type: "string" },
  region: { type: "string" },
  env: { type: "string" },
  author: { type: "string" },
  tag: { type: "string", multiple: true },
  "from-envfile": { type: "string" },
  "allow-unignored": { type: "boolean", default: false },
  "env-file": { type: "string" },
  "skip-env-check": { type: "boolean", default: false },
  permissions: { type: "boolean", default: false },
  "local-env": { type: "string" },
  "no-local-env": { type: "boolean", default: false },
  "no-build": { type: "boolean", default: false },
  "allow-missing-env": { type: "boolean", default: false },
  "skip-dns-check": { type: "boolean", default: false },
  "dns-server": { type: "string" },
  domain: { type: "string" },
  dir: { type: "string" },
  arn: { type: "string" },
  "write-policies": { type: "string" },
  path: { type: "string" },
  all: { type: "boolean", default: false },
  "auto-approve": { type: "boolean", default: false },
  state: { type: "string" },
  from: { type: "string" },
  "allow-empty-remote": { type: "boolean", default: false },
  "ignore-unsaved": { type: "boolean", default: false },
  force: { type: "boolean", default: false },
  help: { type: "boolean", short: "h", default: false },
} as const;

function parseCli() {
  return parseArgs({ allowPositionals: true, options: CLI_OPTIONS });
}

type Values = ReturnType<typeof parseCli>["values"];

async function main() {
  const { values, positionals } = parseCli();
  const [command, ...args] = positionals;
  if (!command || values.help) {
    console.log(USAGE);
    process.exit(command || values.help ? 0 : 1);
  }

  const configPath = path.resolve(values.config!);
  const workDir = path.join(path.dirname(configPath), ".cloudgear");
  const statePath = path.join(workDir, "state.json");
  debug("cli", `command ${command}`, { args, config: configPath, state: statePath, cwd: process.cwd(), region: values.region });
  if (isDebug()) {
    debug("cli", "environment", {
      CLOUDGEAR_DNS_DRIVER: process.env.CLOUDGEAR_DNS_DRIVER,
      CLOUDGEAR_BLOB_DRIVER: process.env.CLOUDGEAR_BLOB_DRIVER,
      CLOUDGEAR_CERT_DRIVER: process.env.CLOUDGEAR_CERT_DRIVER,
      CLOUDGEAR_CDN_DRIVER: process.env.CLOUDGEAR_CDN_DRIVER,
      AWS_REGION: process.env.AWS_REGION,
      AWS_PROFILE: process.env.AWS_PROFILE,
    });
  }

  let opened: Promise<StateStore> | undefined;
  const getStore = () => (opened ??= createStateStore({ url: stateLocation(values.state), localFile: statePath }));
  const locking = command === "apply" || command === "destroy" || command === "import" || (command === "state" && args[0] === "push");
  const lock = locking ? await holdLock(await getStore(), { command: [command, ...args].join(" ") }) : undefined;
  try {
    await dispatch(command, args, values, { configPath, workDir, statePath, getStore, lock });
  } finally {
    await lock?.release();
  }
}

interface CommandContext {
  configPath: string;
  workDir: string;
  statePath: string;
  getStore: () => Promise<StateStore>;
  lock?: LockHandle;
}

function readEnvFile(file: string): Record<string, string> {
  if (!fs.existsSync(file)) throw new Error(`--env-file ${file} does not exist`);
  return parseEnvFile(fs.readFileSync(file, "utf8"), file);
}

async function dispatch(command: string, args: string[], values: Values, { configPath, workDir, statePath, getStore, lock }: CommandContext): Promise<void> {
  switch (command) {
    case "generate": {
      const entry = args[0];
      if (!entry) throw new Error("Usage: cloudgear generate <entry.ts>");
      const { config, warnings, env, localEnv } = await generate({
        entry,
        configPath,
        buildDir: path.join(workDir, "build"),
        project: values.project,
        invokers: values.invoker,
        reservedConcurrency: values["reserved-concurrency"] === undefined ? undefined : Number(values["reserved-concurrency"]),
        skipBuild: values["no-build"],
        setupEnv: values["env-file"] ? { ...readEnvFile(values["env-file"]), ...process.env } : undefined,
        localEnvPath: values["no-local-env"] ? undefined : path.resolve(values["local-env"] ?? path.join(path.dirname(configPath), "local.env")),
      });
      for (const warning of warnings) console.warn(`warning: ${warning}`);
      console.log(
        `cloudgear: ${config.function.length} function(s), ${config.resource.length} resource(s) -> ${path.relative(process.cwd(), configPath)}`,
      );
      if (localEnv?.added.length) console.log(`cloudgear: ${localEnv.created ? "created" : "added"} ${localEnv.added.length} variable(s) ${localEnv.created ? "in" : "to"} ${path.relative(process.cwd(), localEnv.file)}: ${localEnv.added.join(", ")}`);
      const missing = missingEnv(env);
      if (missing.length && !values["allow-missing-env"]) throw new Error(`${formatMissingEnv(missing)}\nPass --allow-missing-env to generate anyway.`);
      return;
    }
    case "plan": {
      const config = readConfig(configPath);
      const store = await getStore();
      const { state } = await store.load(config.project, config.provider);
      debug("cli", "state loaded", { entries: Object.keys(state.entries).length });
      const planned = withSiteChanges(plan(config, state), path.dirname(configPath));
      console.log(formatPlan(planned));
      if (values.permissions) printPermissions(planned);
      return;
    }
    case "check-dns": {
      const config = readConfig(configPath);
      const store = await getStore();
      const { state } = await store.load(config.project, config.provider);
      if (fakeDrivers()) {
        console.log("cloudgear: a CLOUDGEAR_*_DRIVER is set; the DNS check is skipped");
        return;
      }
      const check = await checkDns(plan(config, state), systemLookup(values["dns-server"]));
      if (check.problems.length || check.unchecked.length) console.log(formatDnsCheck(check));
      if (check.problems.length) throw new Error("The DNS check found problems");
      console.log(check.unchecked.length ? "cloudgear: DNS could not be fully checked" : "cloudgear: DNS looks ready");
      return;
    }
    case "apply":
    case "destroy": {
      const config = readConfig(configPath);
      const store = await getStore();
      const { state } = await store.load(config.project, config.provider);
      assertNoUnpushedLocalState(store, values["allow-empty-remote"]!);
      assertNoUnsavedState(workDir, values["ignore-unsaved"]!);
      const target =
        command === "destroy"
          ? { ...config, resource: [], function: [], certificate: [], cdn: [], api: undefined }
          : config;
      const actions = withSiteChanges(plan(target, state), path.dirname(configPath));
      debug("cli", "planned", () => {
        const counts: Record<string, number> = {};
        for (const a of actions) counts[a.op] = (counts[a.op] ?? 0) + 1;
        return counts;
      });
      console.log(formatPlan(actions));
      if (values.permissions) printPermissions(actions);
      if (command === "apply" && config.function.length && !values["skip-env-check"]) {
        await checkEnvironment(config, values.region);
      }
      if (command === "apply" && hasChanges(actions) && !values["skip-dns-check"] && !fakeDrivers()) {
        const check = await checkDns(actions, systemLookup(values["dns-server"]));
        if (check.unchecked.length) console.warn(check.unchecked.map((u) => `warning: ${u}`).join("\n"));
        if (check.problems.length) throw new Error(`The DNS check found problems:\n${check.problems.map((p) => `  - ${p}`).join("\n")}\nPass --skip-dns-check to deploy anyway.`);
      }
      if (!hasChanges(actions)) {
        console.log("\nNo changes.");
      } else {
        if (!values["auto-approve"] && !(await ask(`\nDo you want to ${command}? [y/N] `, lock))) {
          console.log("Cancelled.");
          return;
        }
        try {
          await apply(actions, state, await drivers(actions, config, configPath, values.region, deployTags(config, configPath, values)), {
            save: preserveOnFailure(store, workDir),
            shouldStop: () => !!lock?.signal.aborted,
            log: (message) => console.log(`cloudgear: ${message}`),
          });
          console.log(`cloudgear: ${command} complete`);
          for (const entry of command === "apply" ? Object.values(state.entries) : []) {
            if (entry.type === "@aws.ApiGateway" && entry.outputs.url) {
              console.log(`cloudgear: api ${entry.outputs.url} (${entry.outputs.domain_name})`);
              continue;
            }
            if (entry.type === "@gcp.CloudCdn" && entry.outputs.address) {
              console.log(`cloudgear: site ${entry.outputs.url} (address ${entry.outputs.address}; HTTPS works once the certificate is active and the load balancer has propagated)`);
              continue;
            }
            if (entry.type !== "@aws.CloudFront" || !entry.outputs.domain_name) continue;
            const status = entry.outputs.status === "Deployed" ? "live" : "still deploying";
            console.log(`cloudgear: site https://${entry.name} (${status}; distribution ${entry.outputs.id}, ${entry.outputs.domain_name})`);
          }
        } finally {
          await writeEndpoints(config, state, workDir, store);
        }
        return;
      }
      await writeEndpoints(config, state, workDir, store);
      return;
    }
    case "dump-distributions": {
      if (values.all && args.length) throw new Error("cloudgear dump-distributions --all takes no domain");
      let domains = args;
      if (!values.all && !args.length) {
        const config = readConfig(configPath);
        domains = [...config.cdn.map((c) => c.domain), ...(config.api?.via === "cloudfront" ? [config.api.domain] : [])];
        if (!domains.length) throw new Error("Name the domains to dump, or pass --all; the config has no CDN");
      }
      const dir = path.resolve(values.dir ?? path.join(workDir, "distributions"));
      const dumped = await dumpDistributions(new CloudFrontClient({ region: "us-east-1" }), values.all ? "all" : domains, dir);
      for (const file of dumped.written) console.log(`cloudgear: wrote ${path.relative(process.cwd(), file)}`);
      for (const domain of dumped.missing) console.warn(`warning: no distribution answers to ${domain}`);
      if (!dumped.written.length || dumped.missing.length) throw new Error(dumped.written.length ? "Some domains have no distribution" : "No distribution was written");
      return;
    }
    case "invalidate": {
      const config = readConfig(configPath);
      const store = await getStore();
      const { state } = await store.load(config.project, config.provider);
      const distribution = pickDistribution(siteDistributions(config, state), values.domain);
      const paths = args.length ? args : ["/*"];
      for (const p of paths) if (!p.startsWith("/")) throw new Error(`Invalidation path "${p}" must start with "/"`);
      if (distribution.type === "@gcp.CloudCdn") {
        const { GoogleAuth } = await import("google-auth-library");
        const auth = new GoogleAuth({ scopes: ["https://www.googleapis.com/auth/cloud-platform"] });
        await invalidateGcpCdn({ http: httpFor(auth), sleep: (ms) => Bun.sleep(ms) }, distribution.outputs.project!, distribution.outputs.url_map!, distribution.name, paths);
        console.log(`cloudgear: invalidation requested for ${paths.join(", ")}`);
        return;
      }
      const id = await invalidateDistribution(new CloudFrontClient({ region: "us-east-1" }), distribution.outputs.id!, paths);
      console.log(`cloudgear: invalidation ${id} started for ${paths.join(", ")}`);
      return;
    }
    case "secrets": {
      const [sub, name] = args;
      const config = readConfig(configPath);
      const region = config.region || values.region || process.env.AWS_REGION || process.env.AWS_DEFAULT_REGION;
      if (sub === "list") {
        for (const status of await secretStatus(config, region)) {
          console.log(`${status.group.path} (${status.group.service})${status.group.all ? " [all]" : ""}`);
          for (const n of status.present) console.log(`  ok       ${n}`);
          for (const n of status.missing) console.log(`  missing  ${n}`);
          for (const n of status.unused) console.log(`  unused   ${n}`);
        }
        return;
      }
      if (sub !== "set") throw new Error("Usage: cloudgear secrets set|list");
      let input: Record<string, string>;
      if (values["from-envfile"]) {
        if (name) throw new Error("Pass either NAME or --from-envfile, not both");
        checkEnvFileIgnored(values["from-envfile"], values["allow-unignored"]!);
        input = parseEnvFile(fs.readFileSync(values["from-envfile"], "utf8"), values["from-envfile"]);
      } else if (name) {
        input = { [name]: (await Bun.stdin.text()).replace(/\r?\n$/, "") };
      } else {
        throw new Error("Usage: cloudgear secrets set <NAME> (value on stdin) | --from-envfile <file>");
      }
      const result = await setSecrets(config, input, { region, only: name, all: values.all, path: values.path });
      for (const w of result.written) console.log(`cloudgear: stored ${w.names.join(", ")} under ${w.path}`);
      if (!result.written.length) console.log("cloudgear: nothing stored");
      if (result.missing.length) console.warn(`warning: not provided: ${result.missing.join(", ")}`);
      if (result.empty.length) console.warn(`warning: empty values skipped: ${result.empty.join(", ")}`);
      if (result.undeclared.length) console.warn(`warning: declared nowhere, skipped (use --all to store): ${result.undeclared.join(", ")}`);
      return;
    }
    case "import": {
      const config = readConfig(configPath);
      const store = await getStore();
      const { state } = await store.load(config.project, config.provider);
      assertNoUnpushedLocalState(store, values["allow-empty-remote"]!);
      assertNoUnsavedState(workDir, values["ignore-unsaved"]!);
      const [first, second, third] = args;
      const policyDir = values["write-policies"];
      if (policyDir !== undefined && !policyDir.trim()) throw new Error("--write-policies needs a directory");
      const policyErrors: string[] = [];
      // After the import is saved and reported: a file that cannot be written must not hide that the import worked.
      const writePoliciesAfter = (files: { path: string; content: string }[]) => {
        try {
          if (policyDir && files.length) planPolicyFiles(policyDir, files);
          writePolicyFiles(policyDir, files);
        } catch (err) {
          policyErrors.push((err as Error).message);
        }
      };
      if (!values.all && !first && !values.arn) throw new Error("Usage: cloudgear import <name> [physical-id] | cloudgear import <type> <name> | cloudgear import --arn <arn> | cloudgear import --all");
      if (values.arn !== undefined && !values.arn.startsWith("arn:")) throw new Error(`--arn "${values.arn}" is not an ARN`);
      const arnType = values.arn ? typeOfArn(values.arn) : undefined;
      const arnBucket = !values.all && !first && arnType === "@aws.S3" ? bucketOfArn(values.arn!, true) : undefined;
      const blobs = config.resource.filter((r) => isBlobType(r.type));
      // ARN names the physical bucket; config name only when unmatched.
      const byArn = arnBucket ? (blobs.filter((r) => r.physical_name === arnBucket).length ? blobs.filter((r) => r.physical_name === arnBucket) : blobs.filter((r) => r.name === arnBucket)) : [];
      if (byArn.length > 1) throw new Error(`${values.arn} fits several resources (${byArn.map((r) => r.name).join(", ")}); say which: cloudgear import <name> --arn <arn>`);
      const bucket = !values.all && first && !first.startsWith("@") ? blobs.find((r) => r.name === first) : byArn[0];
      if (arnBucket && !bucket) throw new Error(`No bucket named "${arnBucket}" is in ${values.config}; run \`cloudgear plan\` to see the names`);
      if (bucket) {
        const existing = state.entries[stateKey(bucket)];
        if (existing && !existing.imported) {
          throw new Error(`${bucket.type} ${bucket.name} is already managed by cloudgear; destroy it before importing another`);
        }
        if (values.arn && second) throw new Error("Give the bucket's ARN with --arn or as the second argument, not both");
        if (third) throw new Error("Usage: cloudgear import <bucket> [physical-id | arn]");
        if (first && arnType && arnType !== "@aws.S3") throw new Error(`${values.arn} is not a bucket ARN, but "${first}" is a bucket`);
        const given = values.arn ?? second;
        const physical = given?.startsWith("arn:") ? bucketOfArn(given) : (given ?? bucket.physical_name);
        assertS3BucketName(physical);
        state.entries[stateKey(bucket)] = {
          kind: "resource",
          type: bucket.type,
          name: bucket.name,
          physical_name: physical,
          imported: true,
          spec: { physical_name: physical },
          outputs: {},
        };
        await store.save(state);
        console.log(`cloudgear: imported ${bucket.type} ${bucket.name} as "${physical}"`);
        if (policyDir) {
          // The bucket policy is read from the bucket that was named, under its physical name.
          const planned = plan(config, { ...state, entries: {} }).map((a) => (a.key === stateKey(bucket) && a.desired ? { ...a, desired: { ...a.desired, physical_name: physical } } : a));
          const deployers = await drivers(planned.filter((a) => a.key === stateKey(bucket)), config, configPath, values.region, deployTags(config, configPath, values));
          const scratch = { ...state, entries: {} };
          const exported = await adoptEntries(planned, scratch, deployers, (a) => a.key === stateKey(bucket), { exportPolicies: true });
          for (const note of exported.notes) console.warn(`warning: ${note}`);
          for (const item of exported.failed) console.warn(`warning: ${item}`);
          writePoliciesAfter(exported.files);
          if (policyErrors.length) throw new Error(`The policy files could not be written: ${policyErrors.join("; ")}`);
        }
        return;
      }

      const typed = first?.startsWith("@") ? first : undefined;
      const name = typed ? second : first;
      if (typed && arnType && typed !== arnType) throw new Error(`${values.arn} is a ${arnType} ARN, not a ${typed} one`);
      if (values.all && first) throw new Error("cloudgear import --all takes no name");
      if (values.all && values.arn) throw new Error("--arn names one thing; it cannot be used with --all");
      if (typed && !name) throw new Error(`Usage: cloudgear import ${typed} <name>`);
      if (!values.all && (typed ? third : second)) throw new Error("A physical id can only be given for a bucket from the config's resources; other things are found by name");
      const planned = plan(config, state);
      if (values.arn && !first) {
        const deployers = await drivers(planned.filter((a) => a.type === arnType), config, configPath, values.region, deployTags(config, configPath, values));
        const found = await adoptByArn(planned, state, deployers, arnType!, values.arn, !!values["write-policies"]);
        await store.save(state);
        reportAttached(syncAttached(configPath, state));
        for (const item of found.adopted) console.log(`cloudgear: imported ${item}`);
        for (const note of found.notes) console.warn(`warning: ${note}`);
        writePoliciesAfter(found.files);
        if (!found.adopted.length && !found.files.length) throw new Error(`No ${arnType} in ${values.config} fits ${values.arn}${found.failed.length ? `:\n  ${found.failed.join("\n  ")}` : ""}`);
        console.log("cloudgear: run `cloudgear plan`; imported things show as updates until `cloudgear apply` brings them in line with the config");
        if (policyErrors.length) throw new Error(`The policy files could not be written: ${policyErrors.join("; ")}`);
        return;
      }
      const wantedType = typed ?? arnType;
      const select = (action: PlannedAction) => values.all || (action.name === name && (!wantedType || action.type === wantedType));
      const chosen = planned.filter(select);
      if (!values.all) {
        if (!chosen.length) throw new Error(`Nothing named "${name}"${wantedType ? ` of type ${wantedType}` : ""} is in ${values.config}; run \`cloudgear plan\` to see the names`);
        if (chosen.length > 1) throw new Error(`"${name}" names several things (${chosen.map((a) => a.type).join(", ")}); say which: cloudgear import <type> ${name}`);
      }
      const deployers = await drivers(chosen, config, configPath, values.region, deployTags(config, configPath, values));
      const hint = values.arn || values["write-policies"] ? { ...(values.arn ? { arn: values.arn } : {}), ...(values["write-policies"] ? { exportPolicies: true } : {}) } : undefined;
      const result = await adoptEntries(planned, state, deployers, select, hint);
      await store.save(state);
      reportAttached(syncAttached(configPath, state));
      for (const item of result.adopted) console.log(`cloudgear: imported ${item}`);
      for (const note of result.notes) console.warn(`warning: ${note}`);
      writePoliciesAfter(result.files);
      if (values.all) {
        for (const item of result.missing) console.log(`cloudgear: not found in the cloud, apply will create it: ${item}`);
        if (result.skipped.length) console.log(`cloudgear: skipped (already in state, or cannot be imported): ${result.skipped.join(", ")}`);
      }
      if (result.adopted.length) console.log("cloudgear: run `cloudgear plan`; imported things show as updates until `cloudgear apply` brings them in line with the config");
      if (policyErrors.length) throw new Error(`The policy files could not be written: ${policyErrors.join("; ")}`);
      if (result.failed.length) throw new Error(`These could not be imported (the rest were saved):\n  ${result.failed.join("\n  ")}`);
      if (!values.all && result.missing.length) throw new Error(`${result.missing[0]} was not found in the cloud`);
      if (!values.all && result.skipped.length && !result.files.length) throw new Error(`${result.skipped[0]} is already in state or cannot be imported`);
      return;
    }
    case "state": {
      const config = args[0] === "push" ? readConfig(configPath) : undefined;
      await stateCommand(args[0], await getStore(), { force: values.force!, workDir, statePath, from: values.from, project: config?.project, provider: config?.provider });
      return;
    }
    default:
      throw new Error(`Unknown command "${command}"\n\n${USAGE}`);
  }
}

// Object ARNs `.../key` are cut back to the bucket.
function bucketOfArn(arn: string, bucketOnly = false): string {
  const parsed = parseArn(arn);
  if (bucketOnly && parsed?.service === "s3" && parsed.resource.includes("/") && !parsed.region) throw new Error(`"${arn}" names an object, not a bucket`);
  const name = parsed?.service === "s3" && !parsed.region ? /^([^/]+)/.exec(parsed.resource)?.[1] : undefined;
  if (!name) throw new Error(`"${arn}" is not an S3 bucket ARN${parsed?.resource.startsWith("accesspoint/") ? " (an access point's ARN does not name the bucket)" : ""}`);
  assertS3BucketName(name);
  return name;
}

async function writeEndpoints(config: CloudgearConfig, state: State, workDir: string, store: StateStore): Promise<void> {
  const endpointsPath = path.join(workDir, "endpoints.json");
  const endpoints = endpointsFrom(config, state);
  let json: string | undefined;
  if (hasEndpoints(endpoints)) {
    json = `${JSON.stringify(endpoints, null, 2)}\n`;
    fs.mkdirSync(workDir, { recursive: true });
    fs.writeFileSync(endpointsPath, json);
    console.log(`cloudgear: endpoints -> ${path.relative(process.cwd(), endpointsPath)}`);
  } else {
    fs.rmSync(endpointsPath, { force: true });
    console.log("cloudgear: no deployed endpoints");
  }
  try {
    await store.saveEndpoints(json);
  } catch (err) {
    console.warn(`warning: endpoints were not stored at ${store.describe()}: ${err instanceof Error ? err.message : err}`);
  }
}

function readConfig(configPath: string): CloudgearConfig {
  if (!fs.existsSync(configPath)) {
    throw new Error(`${path.relative(process.cwd(), configPath)} not found; run \`cloudgear generate <entry.ts>\` first`);
  }
  return decodeConfig(fs.readFileSync(configPath, "utf8"));
}

function gitUserName(cwd: string): string {
  try {
    return Bun.spawnSync(["git", "config", "user.name"], { cwd, stdout: "pipe", stderr: "ignore" }).stdout.toString().trim();
  } catch {
    return "";
  }
}

function deployTags(config: CloudgearConfig, configPath: string, values: { env?: string; author?: string; tag?: string[] }): Tags {
  const extra: Tags = {};
  for (const pair of values.tag ?? []) {
    const at = pair.indexOf("=");
    if (at < 1) throw new Error(`--tag expects key=value, got "${pair}"`);
    extra[pair.slice(0, at)] = pair.slice(at + 1);
  }
  const author = values.author ?? (gitUserName(path.dirname(configPath)) || process.env.USER);
  return baseTags({ project: config.project, version: pkg.version, env: values.env, author, extra });
}

async function drivers(actions: PlannedAction[], config: CloudgearConfig, configPath: string, region: string | undefined, tags: Tags): Promise<Drivers> {
  const providers = providersNeeded(actions);
  debug("cli", "providers", { providers });
  const all: Drivers = {};
  for (const provider of providers) {
    const factory = DEPLOYERS[provider];
    if (!factory) throw new Error(`Provider "${provider}" has no deploy drivers yet; the config can be planned but not applied`);
    Object.assign(all, await factory(config, configPath, region, tags));
  }
  return all;
}

const DEPLOYERS: Record<string, (config: CloudgearConfig, configPath: string, region: string | undefined, tags: Tags) => Promise<Drivers>> = {
  aws: awsDeployers,
  gcp: async (config, configPath, region, tags) => {
    const { Storage, IdempotencyStrategy } = await import("@google-cloud/storage");
    const { GoogleAuth } = await import("google-auth-library");
    const auth = new GoogleAuth({ scopes: ["https://www.googleapis.com/auth/cloud-platform"] });
    const clients = new Map<string, StorageLike>();
    return gcpDrivers({
      storage: (project) => {
        if (!clients.has(project)) clients.set(project, new Storage({ projectId: project, authClient: auth, retryOptions: { idempotencyStrategy: IdempotencyStrategy.RetryAlways } }) as unknown as StorageLike);
        return clients.get(project)!;
      },
      defaultProject: () => auth.getProjectId(),
      siteRoot: path.dirname(configPath),
      labels: tags,
      log: (message) => console.log(`cloudgear: ${message}`),
      functions: {
        http: httpFor(auth),
        // Precedence: router option, then --region, then the environment.
        region: config.region || region || process.env.GOOGLE_CLOUD_REGION || process.env.CLOUDSDK_COMPUTE_REGION,
        sleep: (ms) => Bun.sleep(ms),
        ...bundleReaders(path.dirname(configPath)),
      },
      edge: {
        http: httpFor(auth),
        sleep: (ms) => Bun.sleep(ms),
        dns: async (provider, zone, token) => createDnsDriver(provider as DnsProvider, zone, token ? { token: await readSecretRef(token, region ?? "") } : undefined),
      },
    });
  },
  neon: async () => neonDrivers({ apiKey: neonApiKey(), log: (message) => console.log(`cloudgear: ${message}`) }),
};

// Reads a function's bundle and the files it includes, checking them against the config's hash.
function bundleReaders(configDir: string): { readBundle: (fn: FunctionSpec) => Uint8Array; readIncluded: (fn: FunctionSpec) => { name: string; data: Uint8Array }[] } {
  const verified = new Map<string, { name: string; data: Uint8Array }[]>();
  return {
    readBundle: (fn) => {
      const file = path.resolve(configDir, fn.bundle.path);
      const filesDir = path.join(path.dirname(file), INCLUDED_DIR);
      const index = new Uint8Array(fs.readFileSync(file));
      const files = (fn.include ?? []).map((rel) => ({ name: rel, data: new Uint8Array(fs.readFileSync(includedPath(filesDir, rel))) }));
      if (hashContents(index, files.map((f) => ({ rel: f.name, data: f.data }))) !== fn.bundle.sha256) {
        throw new Error(
          fn.bundle.archive
            ? `${fn.bundle.path} does not match the config's sha256; set the config's bundle sha256 to the SHA-256 of the zip (\`generate\` does not write archive functions)`
            : `${fn.bundle.path} does not match the config's sha256; re-run \`cloudgear generate\``,
        );
      }
      verified.set(fn.physical_name, files);
      return index;
    },
    readIncluded: (fn) => {
      const files = verified.get(fn.physical_name);
      if (!files) throw new Error(`${fn.physical_name}: its bundle has not been verified yet`);
      return files;
    },
  };
}

async function awsDeployers(config: CloudgearConfig, configPath: string, region: string | undefined, tags: Tags): Promise<Drivers> {
  // Precedence: router option, then --region, then environment.
  const resolvedRegion = config.region || region || process.env.AWS_REGION || process.env.AWS_DEFAULT_REGION;
  debug("cli", "region", { fromConfig: config.region, flag: region, env: process.env.AWS_REGION ?? process.env.AWS_DEFAULT_REGION, resolved: resolvedRegion });
  if (!resolvedRegion) throw new Error("Set the router's region option, --region or AWS_REGION to deploy");
  const configDir = path.dirname(configPath);
  // Credentials are read when the first record is written.
  if (process.env.CLOUDGEAR_DNS_DRIVER === "memory") {
    console.warn("warning: CLOUDGEAR_DNS_DRIVER=memory is set; no real DNS records will be written");
  }
  return awsDrivers({
    region: resolvedRegion,
    tags,
    dns: async (provider, zone, token) =>
      createDnsDriver(provider as DnsProvider, zone, token ? { token: await readSecretRef(token, resolvedRegion) } : undefined),
    log: (message) => console.log(`cloudgear: ${message}`),
    siteRoot: configDir,
    ...bundleReaders(configDir),
  });
}

main().catch((err) => {
  console.error(`cloudgear: ${err instanceof Error ? err.message : err}`);
  if (isDebug()) {
    debug("cli", `failed: ${errorSummary(err)}`);
    if (err instanceof Error && err.stack) console.error(err.stack);
  }
  process.exit(1);
});
