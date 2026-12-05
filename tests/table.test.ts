import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import { Table, TABLE_FIELDS, TABLE_PROVIDERS, type TableDriver } from "@cloudgear/table";
import { createDynamoDbDriver } from "@cloudgear/table/drivers/dynamodb";
import { resetMemoryTables } from "@cloudgear/table/drivers/memory";

beforeEach(() => {
  process.env.CLOUDGEAR_TABLE_DRIVER = "memory";
  process.env.CLOUDGEAR_TABLE_ORDERS = "orders-prod";
});

afterEach(() => {
  delete process.env.CLOUDGEAR_TABLE_DRIVER;
  delete process.env.CLOUDGEAR_TABLE_ORDERS;
  resetMemoryTables();
});

const orders = (options = {}) => new Table("aws", "orders", { partitionKey: "customer", sortKey: "id", ...options });

describe("Table declaration", () => {
  test("the schema lists the provider and the fields", () => {
    expect(TABLE_PROVIDERS).toEqual(["aws"]);
    expect(TABLE_FIELDS).toEqual(["provider", "name", "partition_key", "partition_key_type", "sort_key", "sort_key_type", "ttl_attribute", "region", "allow_destroy"]);
  });

  test("refuses what cannot work", () => {
    expect(() => new Table("gcp" as never, "t", { partitionKey: "id" })).toThrow('Table provider "gcp" is not supported yet (supported: aws)');
    expect(() => new Table("aws", "1bad", { partitionKey: "id" })).toThrow('Invalid table name "1bad"');
    expect(() => new Table("aws", "t", { partitionKey: "has space" })).toThrow('Invalid partition key "has space"');
    expect(() => new Table("aws", "t", { partitionKey: "id", sortKey: "id" })).toThrow('The sort key "id" is the partition key');
    expect(() => new Table("aws", "t", { partitionKey: "id", sortKeyType: "number" })).toThrow("sortKeyType needs a sortKey");
    expect(() => new Table("aws", "t", { partitionKey: "id", partitionKeyType: "date" as never })).toThrow('Unsupported key type "date"');
    expect(() => new Table("aws", "t", { partitionKey: "id", ttlAttribute: "id" })).toThrow('The ttl attribute "id" is a key');
  });

  test("the physical name comes from the environment", () => {
    expect(Table.envVarFor("my-orders")).toBe("CLOUDGEAR_TABLE_MY_ORDERS");
    expect(orders().tableName).toBe("orders-prod");
    delete process.env.CLOUDGEAR_TABLE_ORDERS;
    expect(() => orders().tableName).toThrow("CLOUDGEAR_TABLE_ORDERS is not set");
  });
});

describe("Table with the memory driver", () => {
  test("puts, gets and deletes by key", async () => {
    const table = orders();
    expect(await table.get({ partition: "ann", sort: "1" })).toBeUndefined();
    await table.put({ customer: "ann", id: "1", total: 5 });
    expect(await table.get({ partition: "ann", sort: "1" })).toEqual({ customer: "ann", id: "1", total: 5 });
    await table.delete({ partition: "ann", sort: "1" });
    expect(await table.get({ partition: "ann", sort: "1" })).toBeUndefined();
  });

  test("ifNotExists keeps the first item", async () => {
    const table = orders();
    expect(await table.put({ customer: "ann", id: "1", v: 1 }, { ifNotExists: true })).toBe(true);
    expect(await table.put({ customer: "ann", id: "1", v: 2 }, { ifNotExists: true })).toBe(false);
    expect((await table.get({ partition: "ann", sort: "1" }))?.v).toBe(1);
    expect(await table.put({ customer: "ann", id: "1", v: 3 })).toBe(true);
  });

  test("queries a partition in sort order, by prefix, descending and in pages", async () => {
    const table = orders();
    for (const id of ["a1", "a2", "b1", "a3"]) await table.put({ customer: "ann", id });
    await table.put({ customer: "bob", id: "a1" });
    expect((await table.query({ partition: "ann" })).items.map((i) => i.id)).toEqual(["a1", "a2", "a3", "b1"]);
    expect((await table.query({ partition: "ann", sortBeginsWith: "a" })).items.map((i) => i.id)).toEqual(["a1", "a2", "a3"]);
    expect((await table.query({ partition: "ann", descending: true, limit: 2 })).items.map((i) => i.id)).toEqual(["b1", "a3"]);
    const first = await table.query({ partition: "ann", limit: 3 });
    expect(first.next).toEqual({ partition: "ann", sort: "a3" });
    const second = await table.query({ partition: "ann", limit: 3, startAfter: first.next });
    expect(second.items.map((i) => i.id)).toEqual(["b1"]);
    expect(second.next).toBeUndefined();
  });

  test("checks keys and inputs before the driver is reached", async () => {
    const table = orders();
    await expect(table.get({ partition: "", sort: "1" })).rejects.toThrow('The partition key of table "orders" must be a non-empty string');
    await expect(table.get({ partition: "ann" })).rejects.toThrow("The sort key");
    await expect(table.put({ customer: "ann" })).rejects.toThrow("The sort key");
    await expect(table.query({ partition: "ann", limit: 0 })).rejects.toThrow("Invalid limit 0");
    const numeric = new Table("aws", "orders", { partitionKey: "n", partitionKeyType: "number" });
    await expect(numeric.get({ partition: "x" })).rejects.toThrow("finite number");
    await expect(numeric.get({ partition: 1, sort: "x" })).rejects.toThrow("has no sort key");
    await expect(numeric.query({ partition: 1, sortBeginsWith: "a" })).rejects.toThrow("has no sort key");
    await expect(numeric.put({ n: 1, blob: "x".repeat(400 * 1024) })).rejects.toThrow("at most 409600");
  });

  test("a full last page still has a cursor, as DynamoDB does, and the next page is empty", async () => {
    const table = orders();
    for (const id of ["a", "b"]) await table.put({ customer: "ann", id });
    const page = await table.query({ partition: "ann", limit: 2 });
    expect(page.next).toEqual({ partition: "ann", sort: "b" });
    expect((await table.query({ partition: "ann", limit: 2, startAfter: page.next })).items).toEqual([]);
  });

  test("undefined values are dropped, binary counts at its length, and a start key must be in the partition", async () => {
    const table = orders();
    await table.put({ customer: "ann", id: "1", note: undefined, blob: new Uint8Array(100_000) });
    expect(Object.keys((await table.get({ partition: "ann", sort: "1" }))!)).toEqual(["customer", "id", "blob"]);
    await expect(table.query({ partition: "ann", startAfter: { partition: "bob", sort: "x" } })).rejects.toThrow("another partition");
    const numeric = new Table("aws", "orders", { partitionKey: "p", sortKey: "n", sortKeyType: "number" });
    await expect(numeric.query({ partition: "x", sortBeginsWith: "1" })).rejects.toThrow("needs a string or binary sort key");
  });

  test("sort keys order by UTF-8 bytes", async () => {
    const table = orders();
    for (const id of ["\u{1F600}", "\uFF5E"]) await table.put({ customer: "ann", id });
    expect((await table.query({ partition: "ann" })).items.map((i) => i.id)).toEqual(["\uFF5E", "\u{1F600}"]);
  });

  test("a driver in the options is used as given", async () => {
    const calls: string[] = [];
    const driver: TableDriver = { get: async () => (calls.push("get"), undefined), put: async () => (calls.push("put"), true), delete: async () => {}, query: async () => ({ items: [] }) };
    await orders({ driver }).get({ partition: "a", sort: "b" });
    expect(calls).toEqual(["get"]);
  });
});

describe("DynamoDB driver", () => {
  const driverFor = (respond: (command: any) => any, sortKey: string | undefined = "id") => {
    const sent: any[] = [];
    const client = { send: async (command: any) => (sent.push(command), respond(command)) };
    return { sent, driver: createDynamoDbDriver({ tableName: "t", schema: { partitionKey: "customer", ...(sortKey ? { sortKey } : {}) } }, client) };
  };

  test("reads with a consistent read and writes conditionally", async () => {
    const { sent, driver } = driverFor(() => ({ Item: { customer: "ann", id: "1" } }));
    expect(await driver.get({ partition: "ann", sort: "1" })).toEqual({ customer: "ann", id: "1" });
    expect(sent[0].input).toEqual({ TableName: "t", Key: { customer: "ann", id: "1" }, ConsistentRead: true });
    await driver.put({ customer: "ann", id: "1" }, true);
    expect(sent[1].input.ConditionExpression).toBe("attribute_not_exists(#pk)");
    expect(sent[1].input.ExpressionAttributeNames).toEqual({ "#pk": "customer" });
  });

  test("a failed condition is false, any other error is raised", async () => {
    const failing = (name: string) =>
      driverFor(() => {
        throw Object.assign(new Error("x"), { name });
      }).driver;
    expect(await failing("ConditionalCheckFailedException").put({ customer: "a", id: "1" }, true)).toBe(false);
    await expect(failing("ConditionalCheckFailedException").put({ customer: "a", id: "1" }, false)).rejects.toThrow("x");
    await expect(failing("ThrottlingException").put({ customer: "a", id: "1" }, true)).rejects.toThrow("x");
  });

  test("queries with a key condition, a prefix, a page size and a start key", async () => {
    const { sent, driver } = driverFor(() => ({ Items: [{ customer: "ann", id: "a1" }], LastEvaluatedKey: { customer: "ann", id: "a1" } }));
    const out = await driver.query({ partition: "ann", sortBeginsWith: "a", limit: 1, descending: true, startAfter: { partition: "ann", sort: "z" } });
    expect(out).toEqual({ items: [{ customer: "ann", id: "a1" }], next: { partition: "ann", sort: "a1" } });
    expect(sent[0].input).toEqual({
      TableName: "t",
      KeyConditionExpression: "#pk = :pk AND begins_with(#sk, :prefix)",
      ExpressionAttributeNames: { "#pk": "customer", "#sk": "id" },
      ExpressionAttributeValues: { ":pk": "ann", ":prefix": "a" },
      ConsistentRead: true,
      ScanIndexForward: false,
      Limit: 1,
      ExclusiveStartKey: { customer: "ann", id: "z" },
    });
  });

  test("deletes by key", async () => {
    const { sent, driver } = driverFor(() => ({}), undefined);
    await driver.delete({ partition: "ann" });
    expect(sent[0].input).toEqual({ TableName: "t", Key: { customer: "ann" } });
  });
});
