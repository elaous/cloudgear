import { describe, expect, test } from "bun:test";
import { DNS, isWithinZone, normalizeCertDomain, normalizeHostname, normalizeRecordName, relativeName, wildcardCovers, type DnsRecordType } from "../packages/dns";
import { VercelDnsDriver } from "../packages/dns/drivers/vercel";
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

  test("vercel", async () => {
    expect(cases.vercel.length).toBeGreaterThan(0);
    for (const c of cases.vercel as VercelCase[]) {
      const calls: unknown[] = [];
      const fake = (async (url: unknown, init: RequestInit) => {
        const u = new URL(String(url));
        const method = String(init.method);
        const body = init.body ? JSON.parse(String(init.body)) : undefined;
        calls.push(body === undefined ? [method, u.pathname] : [method, u.pathname, body]);
        if (method !== "GET") return Response.json({ uid: "new" });
        const until = u.searchParams.get("until");
        const index = until === null ? 0 : Number(until);
        return Response.json({ records: c.pages[index], pagination: { count: c.pages[index]!.length, next: index + 1 < c.pages.length ? index + 1 : null, prev: null } });
      }) as typeof fetch;
      const driver = new VercelDnsDriver("example.com", { token: "t", fetch: fake });
      const a = c.args;
      const run = async () => {
        if (c.op === "upsert") return driver.upsert({ name: a.name, type: a.type as DnsRecordType, values: a.values!, ttl: a.ttl });
        if (c.op === "remove") return driver.remove(a.name, a.type as DnsRecordType);
        return driver.get(a.name, a.type as DnsRecordType);
      };
      if (c.error) {
        await expect(run()).rejects.toThrow(c.error);
        continue;
      }
      const got = await run();
      expect(calls).toEqual(c.calls);
      if (c.op === "get") {
        if (c.out === null) expect(got).toBeNull();
        else expect(got).toMatchObject(c.out as object);
      }
    }
  });
});

type VercelCase = {
  op: "upsert" | "get" | "remove";
  args: { name: string; type: string; values?: string[]; ttl?: number };
  pages: unknown[][];
  calls: unknown[];
  out?: unknown;
  error?: string;
};
