import { isDeepStrictEqual } from "node:util";
import type { BlobDriver } from "@cloudgear/blob";
import type { DnsDriver, DnsRecord } from "@cloudgear/dns";
import type { SecretDriver } from "@cloudgear/secrets";
import type { TableDriver, TableSchema } from "@cloudgear/table";
import shared from "./drivers.json" with { type: "json" };

export interface DriverScenario {
  name: string;
  // Rejects at the first step whose result differs.
  run(): Promise<void>;
}

// The driver given to tableDriverSuite uses this schema.
export const TABLE_SUITE_SCHEMA: TableSchema = { partitionKey: "pk", sortKey: "sk" };

type Kind = "blob" | "secrets" | "table" | "dns";
type Create<D> = () => D | Promise<D>;
type Step = { op: string; out?: unknown } & Record<string, any>;
type Body = string | { $hex: string };

const scenarios: Record<Kind, { name: string; steps: unknown[] }[]> = shared;

// Keys unique to each run let a suite repeat on a store that persists.
const fill = (steps: unknown, zone: string): Step[] =>
  JSON.parse(JSON.stringify(steps).replaceAll("{run}", `cgsuite-${crypto.randomUUID().slice(0, 13)}`).replaceAll("{zone}", zone));

function suite<D>(kind: Kind, create: Create<D>, perform: (driver: D, step: Step) => Promise<unknown>, zone = ""): DriverScenario[] {
  return scenarios[kind].map(({ name, steps }) => ({
    name,
    async run() {
      const driver = await create();
      for (const [index, step] of fill(steps, zone).entries()) {
        const got = await perform(driver, step);
        if (step.out !== undefined && !isDeepStrictEqual(got, step.out)) {
          throw new Error(`${kind} driver, "${name}", step ${index + 1} (${step.op}): expected ${JSON.stringify(step.out)}, got ${JSON.stringify(got)}`);
        }
      }
    },
  }));
}

const unknownOp = (step: Step): Error => new Error(`Unknown step "${step.op}"`);

const toBytes = (body: Body): Uint8Array => (typeof body === "string" ? new TextEncoder().encode(body) : Uint8Array.from(Buffer.from(body.$hex, "hex")));

function toBody(bytes: Uint8Array | null, expected: Body | null): Body | null {
  if (!bytes) return null;
  if (expected !== null && Buffer.compare(toBytes(expected), bytes) === 0) return expected;
  return { $hex: Buffer.from(bytes).toString("hex") };
}

export function blobDriverSuite(create: Create<BlobDriver>): DriverScenario[] {
  return suite("blob", create, async (driver, step) => {
    switch (step.op) {
      case "put":
        return driver.put(step.key, toBytes(step.data));
      case "get":
        return toBody(await driver.get(step.key), step.out as Body | null);
      case "exists":
        return driver.exists(step.key);
      case "delete":
        return driver.delete(step.key);
      case "list":
        return driver.list(step.prefix);
    }
    throw unknownOp(step);
  });
}

export function secretDriverSuite(create: Create<SecretDriver>): DriverScenario[] {
  return suite("secrets", create, async (driver, step) => {
    switch (step.op) {
      case "put":
        return driver.put(step.name, step.value);
      case "get":
        return driver.get(step.name);
      case "getMany":
        return { ...(await driver.getMany(step.names)) };
      case "list":
        return { ...(await driver.list(step.prefix)) };
      case "names":
        return driver.names(step.prefix);
    }
    throw unknownOp(step);
  });
}

export function tableDriverSuite(create: Create<TableDriver>): DriverScenario[] {
  return suite("table", create, async (driver, step) => {
    switch (step.op) {
      case "put":
        return driver.put(step.item, step.ifNotExists ?? false);
      case "get":
        return (await driver.get(step.key)) ?? null;
      case "delete":
        return driver.delete(step.key);
      case "query": {
        const { items, next } = await driver.query(step.input as Parameters<TableDriver["query"]>[0]);
        return { items, next: next ?? null };
      }
    }
    throw unknownOp(step);
  });
}

// Providers may return the values of a record in any order.
const sorted = (record: DnsRecord | null) => record && { name: record.name, type: record.type, values: [...record.values].sort(), ttl: record.ttl };

export function dnsDriverSuite(zone: string, create: Create<DnsDriver>): DriverScenario[] {
  return suite(
    "dns",
    create,
    async (driver, step) => {
      switch (step.op) {
        case "upsert":
          return driver.upsert(step.record);
        case "get":
          return sorted(await driver.get(step.name, step.type));
        case "remove":
          return driver.remove(step.name, step.type);
      }
      throw unknownOp(step);
    },
    zone,
  );
}
