import { afterAll, beforeAll, describe, expect, test } from "bun:test";
import fs from "node:fs";
import path from "node:path";
import { createBlobDriver, registerBlobDriver } from "../packages/blob/driver";
import { createMemoryDriver as createMemoryBlobDriver, MemoryBlobDriver } from "../packages/blob/drivers/memory";
import { createS3Driver } from "../packages/blob/drivers/s3";
import { createDnsDriver, registerDnsDriver } from "../packages/dns/driver";
import { createMemoryDriver as createMemoryDnsDriver } from "../packages/dns/drivers/memory";
import { createRoute53Driver } from "../packages/dns/drivers/route53";
import { blobDriverSuite, type DriverScenario, dnsDriverSuite, secretDriverSuite, TABLE_SUITE_SCHEMA, tableDriverSuite } from "../packages/driver-suite";
import { createSecretDriver, registerSecretDriver, type SecretService } from "../packages/secrets/driver";
import { createMemorySecretDriver } from "../packages/secrets/drivers/memory";
import { createTableDriver, registerTableDriver } from "../packages/table/driver";
import { createDynamoDbDriver } from "../packages/table/drivers/dynamodb";
import { createMemoryTableDriver } from "../packages/table/drivers/memory";

const ZONE = "example.com";
const SERVICE: string = "suite";
const TABLE = { tableName: "suite", schema: TABLE_SUITE_SCHEMA };
const SWITCHES = ["BLOB", "SECRETS", "TABLE", "DNS"].map((kind) => `CLOUDGEAR_${kind}_DRIVER`);
const saved = SWITCHES.map((name) => process.env[name]);

beforeAll(() => {
  for (const name of SWITCHES) delete process.env[name];
  registerBlobDriver("aws", createMemoryBlobDriver);
  registerSecretDriver("aws", SERVICE, createMemorySecretDriver);
  registerTableDriver("aws", createMemoryTableDriver);
  registerDnsDriver("aws", createMemoryDnsDriver);
});

afterAll(() => {
  registerBlobDriver("aws", createS3Driver);
  registerTableDriver("aws", createDynamoDbDriver);
  registerDnsDriver("aws", createRoute53Driver);
  SWITCHES.forEach((name, i) => {
    if (saved[i] !== undefined) process.env[name] = saved[i];
  });
});

const suites: Record<string, DriverScenario[]> = {
  "memory blob driver": blobDriverSuite(() => createMemoryBlobDriver("suite")),
  "registered blob driver": blobDriverSuite(() => createBlobDriver("aws", "suite-registered")),
  "memory secret driver": secretDriverSuite(createMemorySecretDriver),
  "registered secret driver": secretDriverSuite(() => createSecretDriver("aws", { service: SERVICE as SecretService })),
  "memory table driver": tableDriverSuite(() => createMemoryTableDriver(TABLE)),
  "registered table driver": tableDriverSuite(() => createTableDriver("aws", TABLE)),
  "memory DNS driver": dnsDriverSuite(ZONE, () => createMemoryDnsDriver(ZONE)),
  "registered DNS driver": dnsDriverSuite(ZONE, () => createDnsDriver("aws", ZONE)),
};

for (const [name, scenarios] of Object.entries(suites)) {
  describe(name, () => {
    for (const scenario of scenarios) test(scenario.name, scenario.run);
  });
}

test("a driver that loses writes fails the suite", async () => {
  class Forgetful extends MemoryBlobDriver {
    override async put() {}
  }
  const results = await Promise.allSettled(blobDriverSuite(() => new Forgetful()).map((scenario) => scenario.run()));
  const failed = results.filter((result) => result.status === "rejected");
  expect(failed.length).toBe(results.length - 1);
  expect(String(failed[0]?.reason)).toContain('blob driver, "put stores an object that get and exists see", step 2 (get): expected "héllo", got null');
});

test("the shipped scenarios are the shared ones", () => {
  const root = path.resolve(import.meta.dir, "../..");
  const read = (file: string) => fs.readFileSync(path.join(root, file), "utf8");
  expect(read("ts/packages/driver-suite/drivers.json")).toBe(read("tests/conformance/drivers.json"));
});
