import { describe, expect, test } from "bun:test";
import { FunctionRouter } from "../packages/functions";
import cases from "../../tests/conformance/router.json";

type RouteCase = { method: string; path: string; name?: string };

const handler = (() => () => ({}))();

function declared(routes: RouteCase[]): string[] {
  const router = new FunctionRouter("aws");
  for (const route of routes) router.url(route.method as "GET", route.path, handler, route.name === undefined ? undefined : { name: route.name });
  return (router as any).routes.map((r: { name: string }) => r.name);
}

describe("router conformance", () => {
  test("routes", () => {
    expect(cases.routes.length).toBeGreaterThan(0);
    for (const c of cases.routes) {
      if ("error" in c) expect(() => declared(c.routes), JSON.stringify(c.routes)).toThrow(c.error as string);
      else expect(declared(c.routes), JSON.stringify(c.routes)).toEqual(c.out as string[]);
    }
  });

  test("rateLimit", () => {
    expect(cases.rateLimit.length).toBeGreaterThan(0);
    for (const c of cases.rateLimit) {
      const make = () => new FunctionRouter("aws", { rateLimit: { limit: c.limit, windowMs: c.windowMs, ...(c.key ? { key: () => "client" } : {}), ...(c.trustProxy ? { trustProxy: true } : {}), ...(c.trustedHops === undefined ? {} : { trustedHops: c.trustedHops }) } });
      if ("error" in c) expect(make, JSON.stringify(c)).toThrow(c.error as string);
      else expect(make, JSON.stringify(c)).not.toThrow();
    }
  });

  test("rateLimitClient", async () => {
    expect(cases.rateLimitClient.length).toBeGreaterThan(0);
    for (const c of cases.rateLimitClient) {
      const router = new FunctionRouter("aws", { rateLimit: { limit: 1, windowMs: 60_000, ...(c.trustProxy ? { trustProxy: true } : {}), ...(c.trustedHops === undefined ? {} : { trustedHops: c.trustedHops }) } });
      const statuses: number[] = [];
      for (const entry of c.requests as Array<string | null | { xff: string | null; peer: string }>) {
        const forwarded = entry !== null && typeof entry === "object" ? entry.xff : entry;
        const peer = entry !== null && typeof entry === "object" ? entry.peer : undefined;
        const headers: Record<string, string> = forwarded === null ? {} : { "x-forwarded-for": forwarded };
        const server = peer === undefined ? undefined : { requestIP: () => ({ address: peer }) };
        statuses.push((await router.fetch(new Request("http://app/none", { headers }), server)).status);
      }
      expect(statuses, JSON.stringify(c)).toEqual(c.out);
    }
  });

  test("dispatch", async () => {
    expect(cases.dispatch.length).toBeGreaterThan(0);
    for (const c of cases.dispatch) {
      const router = new FunctionRouter("aws", { mode: "local" });
      for (const route of c.routes) router.url(route.method as "GET", route.path, () => ({ ok: true }));
      const res = await router.fetch(new Request(`http://app${c.path}`, { method: c.method }));
      expect(res.status, JSON.stringify(c)).toBe(c.status);
      expect(res.headers.get("allow"), JSON.stringify(c)).toBe(("allow" in c ? c.allow : null) ?? null);
      if ("body" in c) expect(await res.text(), JSON.stringify(c)).toBe(c.body as string);
    }
  });

  test("bodyLimit", async () => {
    expect(cases.bodyLimit.length).toBeGreaterThan(0);
    for (const c of cases.bodyLimit) {
      const router = new FunctionRouter("aws", { mode: "local" }).url("POST", "/n", () => ({ ok: true }));
      const res = await router.fetch(new Request("http://app/n", { method: "POST", body: "x".repeat(c.size), headers: { "content-type": "text/plain" } }));
      expect(res.status, JSON.stringify(c)).toBe(c.status);
      if (c.status === 413) expect(await res.json()).toEqual({ error: "Payload too large" });
    }
  });
});
