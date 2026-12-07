import { describe, expect, test } from "bun:test";
import { Database, assertDatabaseName, assertRegionId } from "../packages/database";
import { redact } from "../packages/debug";
import { Policy, assertPolicyDocument, assertPolicyName, broadStatements } from "../packages/iam";
import { Instance } from "../packages/instance";
import { Network } from "../packages/network";
import { Registry, assertRepositoryName } from "../packages/registry";
import { Stream, assertStreamName } from "../packages/stream";
import cases from "../../tests/conformance/declarations.json";

type Case = { in: any; out?: unknown; error?: string };

function run(table: Case[], fn: (input: any) => unknown) {
  expect(table.length).toBeGreaterThan(0);
  for (const c of table) {
    if ("error" in c) expect(() => fn(c.in)).toThrow(c.error as string);
    else expect(fn(c.in)).toEqual(c.out);
  }
}

const checked = (assert: (name: string) => unknown) => (name: string) => {
  assert(name);
  return name;
};

const withNetwork = (options: any) => (options?.network ? { ...options, network: new Network(options.network.provider) } : options);

const declaration = (build: (provider: any, name: string, options: any) => unknown) => (input: any) => {
  build(input.provider, input.name, withNetwork(input.options));
  return true;
};

describe("declaration conformance", () => {
  test("repository name", () => run(cases.repositoryName, checked(assertRepositoryName)));
  test("stream name", () => run(cases.streamName, checked(assertStreamName)));
  test("database name", () => run(cases.databaseName, checked(assertDatabaseName)));
  test("region id", () => run(cases.regionId, checked(assertRegionId)));
  test("policy name", () => run(cases.policyName, (name) => assertPolicyName(name)));
  test("policy document", () =>
    run(cases.policyDocument, (document) => {
      assertPolicyDocument(document);
      return true;
    }));
  test("broad statements", () => run(cases.broadStatements, broadStatements));
  test("instance", () => run(cases.instance, declaration((provider, name, options) => new Instance(provider, name, options))));
  test("network", () =>
    run(cases.network, (input) => {
      new Network(input.provider, input.options);
      return true;
    }));
  test("registry", () => run(cases.registry, declaration((provider, name, options) => new Registry(provider, name, options))));
  test("stream", () => run(cases.stream, declaration((provider, name, options) => new Stream(provider, name, options))));
  test("database", () => run(cases.database, declaration((provider, name, options) => new Database(provider, name, options))));
  test("policy", () =>
    run(cases.policy, (input) => {
      new Policy(input.provider, { name: input.name, document: input.document });
      return true;
    }));
  test("redact", () => run(cases.redact, (value) => redact(value)));
});
