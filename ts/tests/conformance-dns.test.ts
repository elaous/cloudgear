import { describe, expect, test } from "bun:test";
import { DNS, isWithinZone, normalizeCertDomain, normalizeHostname, normalizeRecordName, relativeName, wildcardCovers } from "../packages/dns";
import cases from "../../tests/conformance/dns.json";

type Case = { in?: string; out?: unknown; error?: string };

function run(table: Case[], fn: (input: string) => unknown) {
  expect(table.length).toBeGreaterThan(0);
  for (const c of table) {
    if (c.error) expect(() => fn(c.in!)).toThrow(c.error);
    else expect(fn(c.in!)).toBe(c.out);
  }
}

describe("dns conformance", () => {
  test("normalizeHostname", () => run(cases.normalizeHostname, normalizeHostname));
  test("normalizeCertDomain", () => run(cases.normalizeCertDomain, normalizeCertDomain));
  test("normalizeRecordName", () => run(cases.normalizeRecordName, normalizeRecordName));
  test("wildcardCovers", () => {
    for (const c of cases.wildcardCovers) expect(wildcardCovers(c.pattern, c.host)).toBe(c.out);
  });
  test("relativeName", () => {
    for (const c of cases.relativeName) {
      if ("error" in c) expect(() => relativeName(c.name, c.zone)).toThrow(c.error);
      else expect(relativeName(c.name, c.zone)).toBe(c.out);
    }
  });
  test("defaultZone", () => {
    for (const c of cases.defaultZone) {
      const dns = new DNS("aws", c.domain);
      expect(dns.zone).toBe(c.zone);
      expect(isWithinZone(dns.domain.replace(/^\*\./, ""), dns.zone)).toBe(true);
    }
  });
});
