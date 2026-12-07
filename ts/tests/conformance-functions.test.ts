import { describe, expect, test } from "bun:test";
import { toFunctionUrlEvent } from "../packages/functions/drivers/gcp";
import { buildInput, compilePath, matchPath, parseBody, response, toHttpResult, vercelRequestFromOriginal } from "../packages/functions/http";
import { regionFromUrl } from "../packages/functions/sign";
import raw from "../../tests/conformance/functions.json";

type PathCase = { route: string; url?: string; params?: Record<string, string> | null; error?: string };
type InputCase = {
  body: string;
  type: string;
  query: string;
  params: Record<string, string>;
  out?: Record<string, unknown>;
  error?: boolean;
};
type RequestCase = {
  url: string;
  headers: Record<string, string>;
  body?: string;
  base64?: string;
  params?: Record<string, string>;
  query: Record<string, string | string[]>;
  cookies: Record<string, string>;
  parsed?: unknown;
  error?: boolean;
};
type GcpCase = {
  method: string;
  url?: string;
  originalUrl?: string;
  headers: Record<string, string | string[]>;
  rawBody?: string;
  rawBase64?: string;
  out: { method: string; path: string; query: string; headers: Record<string, string>; body: string; isBase64Encoded?: boolean };
};
type ResultCase = { body?: unknown; status?: number; headers?: Record<string, string>; out: { status: number; headers: Record<string, string>; body: string } };
type RegionCase = { url: string; region: string | null };
const fixtures = raw as unknown as { path: PathCase[]; input: InputCase[]; request: RequestCase[]; gcp: GcpCase[]; result: ResultCase[]; region: RegionCase[] };

describe("functions conformance", () => {
  test("path", () => {
    expect(fixtures.path.length).toBeGreaterThan(0);
    for (const c of fixtures.path) {
      const label = `${c.route} ${c.url ?? ""}`;
      if (c.url === undefined) {
        expect(() => compilePath(c.route), label).toThrow(c.error as string);
      } else if ("error" in c) {
        expect(() => matchPath(compilePath(c.route), c.url as string), label).toThrow();
      } else {
        const params = matchPath(compilePath(c.route), c.url);
        expect(params === null ? null : { ...params }, label).toEqual(c.params as Record<string, string> | null);
      }
    }
  });

  test("input", () => {
    expect(fixtures.input.length).toBeGreaterThan(0);
    for (const c of fixtures.input) {
      const run = () => buildInput(parseBody(c.body, c.type || null), new URLSearchParams(c.query), c.params);
      if ("error" in c) expect(run, c.body).toThrow();
      else expect({ ...run() }, c.body + c.query).toEqual(c.out as Record<string, unknown>);
    }
  });

  test("request", () => {
    expect(fixtures.request.length).toBeGreaterThan(0);
    for (const c of fixtures.request) {
      const body = c.base64 ?? (c.body ? Buffer.from(c.body).toString("base64") : undefined);
      const run = () => vercelRequestFromOriginal({ method: "POST", url: c.url, headers: c.headers, body }, c.params);
      if (c.error) {
        expect(run, c.url).toThrow();
        continue;
      }
      const req = run();
      expect({ ...req.query }, c.url).toEqual(c.query);
      expect(req.cookies, c.url).toEqual(c.cookies);
      expect(req.body, c.url).toEqual(c.parsed);
    }
  });

  test("gcp", () => {
    expect(fixtures.gcp.length).toBeGreaterThan(0);
    for (const c of fixtures.gcp) {
      const rawBody = c.rawBase64 !== undefined ? new Uint8Array(Buffer.from(c.rawBase64, "base64")) : c.rawBody !== undefined ? new TextEncoder().encode(c.rawBody) : undefined;
      const event = toFunctionUrlEvent({ method: c.method, url: c.url, originalUrl: c.originalUrl, headers: c.headers, rawBody });
      const headers = Object.fromEntries(Object.entries(event.headers ?? {}).map(([name, value]) => [name.toLowerCase(), value]));
      expect({ method: event.requestContext.http.method, path: event.rawPath, query: event.rawQueryString, headers, body: event.body, isBase64Encoded: event.isBase64Encoded ?? false }, c.url ?? c.originalUrl).toEqual({ ...c.out, isBase64Encoded: c.out.isBase64Encoded ?? false });
    }
  });

  test("result", () => {
    expect(fixtures.result.length).toBeGreaterThan(0);
    for (const c of fixtures.result) {
      const got = toHttpResult(response(c.body, { status: c.status, headers: c.headers }));
      expect({ status: got.status, headers: got.headers, body: got.body }, JSON.stringify(c)).toEqual(c.out);
    }
  });

  test("region", () => {
    expect(fixtures.region.length).toBeGreaterThan(0);
    for (const c of fixtures.region) expect(regionFromUrl(c.url) ?? null, c.url).toBe(c.region);
  });
});
