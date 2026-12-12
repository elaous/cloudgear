import { describe, expect, test } from "bun:test";
import { Table, type TableDriver, type TableOptions, type TableProvider } from "../packages/table";
import cases from "../../tests/conformance/table.json";
import { expand, withEnv } from "./conformance-support";

const driver: TableDriver = {
  get: async () => undefined,
  put: async () => true,
  delete: async () => {},
  query: async () => ({ items: [] }),
};

const optionsOf = (c: any): TableOptions => {
  const { provider, name, out, error, ...options } = c;
  return options;
};

describe("table conformance", () => {
  test("declaration", () => {
    expect(cases.declaration.length).toBeGreaterThan(0);
    for (const raw of cases.declaration) {
      const c = expand(raw);
      const make = () => new Table(c.provider as TableProvider, c.name, optionsOf(c));
      if ("error" in c) expect(make, JSON.stringify(raw).slice(0, 80)).toThrow(c.error);
      else expect(make, JSON.stringify(raw).slice(0, 80)).not.toThrow();
    }
  });

  test("envVar", () => {
    for (const c of cases.envVar) expect(Table.envVarFor(c.in)).toBe(c.out);
  });

  test("tableName", () => {
    expect(cases.tableName.length).toBeGreaterThan(0);
    for (const c of cases.tableName) {
      const table = new Table("aws", c.name, { partitionKey: "id" });
      withEnv(Table.envVarFor(c.name), c.env, () => {
        if ("error" in c) expect(() => table.tableName).toThrow(c.error as string);
        else expect(table.tableName).toBe(c.out as string);
      });
    }
  });

  test("operation", async () => {
    expect(cases.operation.length).toBeGreaterThan(0);
    for (const raw of cases.operation) {
      const c = expand(raw);
      const table = new Table("aws", "orders", { ...c.schema, driver });
      const run = () => {
        if (c.op === "get") return table.get(c.key);
        if (c.op === "delete") return table.delete(c.key);
        if (c.op === "put") return table.put(c.item);
        return table.query(c.query ?? { partition: c.partition, sortBeginsWith: c.sortBeginsWith, limit: c.limit, startAfter: c.startAfter });
      };
      const label = `${c.op} ${JSON.stringify(raw).slice(0, 120)}`;
      if ("error" in c) await expect(run(), label).rejects.toThrow(c.error);
      else await run();
    }
  });
});
