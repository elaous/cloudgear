import { describe, expect, test } from "bun:test";
import { normalizeCron } from "../packages/functions/cron";
import cases from "../../tests/conformance/cron.json";

describe("cron conformance", () => {
  test("normalizeCron", () => {
    expect(cases.normalizeCron.length).toBeGreaterThan(0);
    for (const c of cases.normalizeCron) {
      if ("error" in c) expect(() => normalizeCron(c.in), JSON.stringify(c.in)).toThrow(c.error as string);
      else expect(normalizeCron(c.in), JSON.stringify(c.in)).toBe(c.out as string);
    }
  });
});
