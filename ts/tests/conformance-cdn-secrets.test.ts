import { describe, expect, test } from "bun:test";
import { objectPath } from "../packages/cdn";
import { assertSecretName, parseSecretPath } from "../packages/secrets";
import { assertEnvName } from "../packages/secrets/driver";
import cdn from "../../tests/conformance/cdn.json";
import secrets from "../../tests/conformance/secrets.json";

type Case = { in: string; out?: string; error?: string };

function run(table: Case[], fn: (input: string) => unknown) {
  expect(table.length).toBeGreaterThan(0);
  for (const c of table) {
    if ("error" in c) expect(() => fn(c.in)).toThrow(c.error as string);
    else expect(fn(c.in)).toBe(c.out);
  }
}

describe("cdn and secrets conformance", () => {
  test("objectPath", () => run(cdn.objectPath, objectPath));
  test("secret name", () => run(secrets.secretName, assertSecretName));
  test("env name", () => run(secrets.envName, assertEnvName));
  test("secret path", () => {
    expect(secrets.parsePath.length).toBeGreaterThan(0);
    for (const c of secrets.parsePath) {
      if ("error" in c) expect(() => parseSecretPath(c.in)).toThrow(c.error as string);
      else expect(parseSecretPath(c.in)).toEqual({ prefix: c.prefix as string, all: c.all as boolean });
    }
  });
});
