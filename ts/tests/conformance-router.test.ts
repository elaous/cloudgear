import { describe, expect, test } from "bun:test";
import { FunctionRouter } from "../packages/functions";
import { createHandler as createAwsHandler } from "../packages/functions/drivers/aws";
import { createHandler as createGcpHandler } from "../packages/functions/drivers/gcp";
import type { RouteMethod } from "../packages/functions/http";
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

  test("dispatch through the Lambda and GCP entry points", async () => {
    for (const c of cases.dispatch) {
      const routes = c.routes.map((route) => ({ method: route.method as RouteMethod, path: route.path }));
      const fn = () => ({ ok: true });
      const lambda = await createAwsHandler(fn, routes)({ rawPath: c.path, requestContext: { http: { method: c.method } } });
      expect(lambda.statusCode, JSON.stringify(c)).toBe(c.status);
      expect(lambda.headers.allow ?? null, JSON.stringify(c)).toBe(("allow" in c ? c.allow : null) ?? null);
      if ("body" in c) expect(lambda.body, JSON.stringify(c)).toBe(c.body as string);
      const sent: { status: number; headers: Record<string, string | string[]>; body?: string | Uint8Array } = { status: 0, headers: {} };
      const res = {
        status: (code: number) => ((sent.status = code), res),
        set: (name: string, value: string | string[]) => ((sent.headers[name] = value), res),
        send: (body: string | Uint8Array) => ((sent.body = body), res),
      };
      await createGcpHandler(fn, routes)({ method: c.method, url: c.path, headers: {} }, res);
      expect(sent.status, JSON.stringify(c)).toBe(c.status);
      expect(sent.headers.allow ?? null, JSON.stringify(c)).toBe(("allow" in c ? c.allow : null) ?? null);
      if ("body" in c) expect(sent.body, JSON.stringify(c)).toBe(c.body as string);
    }
  });

  test("malformedPath answers 400 on every entry point", async () => {
    expect(cases.malformedPath.length).toBeGreaterThan(0);
    for (const c of cases.malformedPath) {
      const routes = c.routes.map((route) => ({ method: route.method as RouteMethod, path: route.path }));
      const fn = () => ({ ok: true });
      const lambda = await createAwsHandler(fn, routes)({ rawPath: c.path, requestContext: { http: { method: c.method } } });
      expect(lambda.statusCode, JSON.stringify(c)).toBe(400);
      const router = new FunctionRouter("aws", { mode: "local" });
      for (const route of c.routes) router.url(route.method as "GET", route.path, fn);
      expect((await router.fetch(new Request(`http://app${c.path}`, { method: c.method }))).status, JSON.stringify(c)).toBe(400);
    }
  });

  type BodyCase = { framing: string; size: number; declared?: number; path?: string; auth?: string; status: number };

  const bodyRequest = (c: { framing: string; size: number; declared?: number; path?: string }): Request => {
    const url = `http://app${c.path ?? "/n"}`;
    const headers: Record<string, string> = { "content-type": "text/plain" };
    if (c.framing === "chunked") {
      const bytes = new TextEncoder().encode("x".repeat(c.size));
      const body = new ReadableStream({ start: (controller) => { controller.enqueue(bytes); controller.close(); } });
      return new Request(url, { method: "POST", body, headers, duplex: "half" } as RequestInit);
    }
    headers["content-length"] = String(c.declared ?? c.size);
    return new Request(url, { method: "POST", body: "x".repeat(c.size), headers });
  };

  test("bodyLimit", async () => {
    expect(cases.bodyLimit.length).toBeGreaterThan(0);
    for (const c of cases.bodyLimit as BodyCase[]) {
      const router = new FunctionRouter("aws", { mode: "local", ...(c.auth === "deny" ? { authenticate: async () => null } : {}) }).url("POST", "/n", () => ({ ok: true }));
      const request = bodyRequest(c);
      expect(request.headers.has("content-length"), JSON.stringify(c)).toBe(c.framing === "length");
      const res = await router.fetch(request);
      expect(res.status, JSON.stringify(c)).toBe(c.status);
      if (c.status === 413) expect(await res.json()).toEqual({ error: "Payload too large" });
    }
  });

  test("bodyLimitRateLimited", async () => {
    expect(cases.bodyLimitRateLimited.length).toBeGreaterThan(0);
    for (const c of cases.bodyLimitRateLimited) {
      const router = new FunctionRouter("aws", { mode: "local", rateLimit: { limit: 1, windowMs: 60_000, key: () => "client" } }).url("POST", "/n", () => ({ ok: true }));
      const statuses: number[] = [];
      for (const step of c.sequence) statuses.push((await router.fetch(bodyRequest({ framing: c.framing, size: step.size }))).status);
      expect(statuses, JSON.stringify(c)).toEqual(c.sequence.map((step) => step.status));
    }
  });

});
