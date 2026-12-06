import { describe, expect, test } from "bun:test";
import { buildInput, compilePath, matchPath, parseBody } from "../packages/functions/http";
import raw from "./conformance/functions.json";

type PathCase = { route: string; url?: string; params?: Record<string, string> | null; error?: string };
type InputCase = {
  body: string;
  type: string;
  query: string;
  params: Record<string, string>;
  out?: Record<string, unknown>;
  error?: boolean;
};
const fixtures = raw as unknown as { path: PathCase[]; input: InputCase[] };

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
});
