import { describe, expect, test } from "bun:test";
import { Cache, type CacheEngine, type CacheProvider, type CacheSize } from "../packages/cache";
import cases from "../../tests/conformance/cache.json";
import { expand, withEnv } from "./conformance-support";

describe("cache conformance", () => {
  test("declaration", () => {
    expect(cases.declaration.length).toBeGreaterThan(0);
    for (const raw of cases.declaration) {
      const c = expand(raw);
      const make = () => new Cache(c.provider as CacheProvider, c.name, { ...(c.engine !== undefined ? { engine: c.engine as CacheEngine } : {}), ...(c.size !== undefined ? { size: c.size as CacheSize } : {}) });
      if ("error" in c) expect(make, c.name).toThrow(c.error);
      else expect(make, c.name).not.toThrow();
    }
  });

  test("envVar", () => {
    expect(cases.envVar.length).toBeGreaterThan(0);
    for (const c of cases.envVar) expect(Cache.envVarFor(c.in)).toBe(c.out);
  });

  test("address", () => {
    expect(cases.address.length).toBeGreaterThan(0);
    for (const raw of cases.address) {
      const c = expand(raw);
      const cache = new Cache("aws", c.name);
      withEnv(Cache.envVarFor(c.name), c.env, () => {
        if ("error" in c) expect(() => ({ host: cache.host, port: cache.port }), String(c.env)).toThrow(c.error);
        else expect({ host: cache.host, port: cache.port }, String(c.env)).toEqual({ host: c.host as string, port: c.port as number });
      });
    }
  });
});
