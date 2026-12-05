import { timed } from "@cloudgear/debug";
import { TABLE_KEY_TYPES, TABLE_PROVIDERS } from "./schema.gen";
import { createTableDriver, type Item, type KeyValue, type QueryInput, type QueryResult, type TableDriver, type TableKey, type TableProvider } from "./driver";

export { createTableDriver, registerTableDriver } from "./driver";
export type { Item, KeyValue, QueryInput, QueryResult, TableDriver, TableDriverFactory, TableDriverOptions, TableKey, TableProvider, TableSchema } from "./driver";
export { TABLE_FIELDS, TABLE_KEY_TYPES, TABLE_PROVIDERS } from "./schema.gen";

export type TableKeyType = (typeof TABLE_KEY_TYPES)[number];

export interface TableOptions {
  partitionKey: string;
  // Default "string".
  partitionKeyType?: TableKeyType;
  sortKey?: string;
  sortKeyType?: TableKeyType;
  // A number attribute holding an expiry in epoch seconds; items past it are deleted.
  ttlAttribute?: string;
  region?: string;
  // Without it, `cloudgear destroy` refuses to delete the table and its data.
  allowDestroy?: boolean;
  driver?: TableDriver;
}

const TABLE_NAME = /^[A-Za-z][A-Za-z0-9_-]{0,254}$/;
const ATTRIBUTE = /^[^\s.#:\[\]]{1,255}$/;
const MAX_TABLE_NAME = 255;
export const MAX_ITEM_BYTES = 400 * 1024;

// A close estimate of DynamoDB's item size: names and values, binary at its length.
export function itemBytes(value: unknown): number {
  if (value === undefined || value === null) return 1;
  if (typeof value === "string") return new TextEncoder().encode(value).length;
  if (typeof value === "number" || typeof value === "bigint") return 21;
  if (typeof value === "boolean") return 1;
  if (value instanceof Uint8Array) return value.length;
  if (value instanceof Set || Array.isArray(value)) return [...(value as Iterable<unknown>)].reduce<number>((sum, v) => sum + itemBytes(v) + 1, 3);
  return Object.entries(value as Record<string, unknown>).reduce((sum, [k, v]) => (v === undefined ? sum : sum + itemBytes(k) + itemBytes(v)), 3);
}

const text = (value: KeyValue): string => (value instanceof Uint8Array ? `b:${Buffer.from(value).toString("hex")}` : `${typeof value}:${value}`);

export function assertTableName(name: string): void {
  if (!TABLE_NAME.test(name)) throw new Error(`Invalid table name "${name}"; start with a letter and use up to ${MAX_TABLE_NAME} letters, digits, "_" or "-"`);
}

function assertAttribute(what: string, name: string): void {
  if (!ATTRIBUTE.test(name)) throw new Error(`Invalid ${what} "${name}"; use 1 to 255 characters without spaces or . # : [ ]`);
}

// Constructing does nothing; `cloudgear apply` creates or adopts the table.
export class Table {
  private driverPromise?: Promise<TableDriver>;

  constructor(
    readonly provider: TableProvider,
    readonly name: string,
    readonly options: TableOptions,
  ) {
    if (!TABLE_PROVIDERS.includes(provider)) throw new Error(`Table provider "${provider}" is not supported yet (supported: ${TABLE_PROVIDERS.join(", ")})`);
    assertTableName(name);
    assertAttribute("partition key", options.partitionKey);
    if (options.sortKey !== undefined) {
      assertAttribute("sort key", options.sortKey);
      if (options.sortKey === options.partitionKey) throw new Error(`The sort key "${options.sortKey}" is the partition key`);
    } else if (options.sortKeyType !== undefined) throw new Error("sortKeyType needs a sortKey");
    for (const type of [options.partitionKeyType, options.sortKeyType]) if (type !== undefined && !TABLE_KEY_TYPES.includes(type)) throw new Error(`Unsupported key type "${type}" (supported: ${TABLE_KEY_TYPES.join(", ")})`);
    if (options.ttlAttribute !== undefined) {
      assertAttribute("ttl attribute", options.ttlAttribute);
      if (options.ttlAttribute === options.partitionKey || options.ttlAttribute === options.sortKey) throw new Error(`The ttl attribute "${options.ttlAttribute}" is a key`);
    }
    if (options.driver) this.driverPromise = Promise.resolve(options.driver);
  }

  static envVarFor(name: string): string {
    return `CLOUDGEAR_TABLE_${name.toUpperCase().replace(/[^A-Z0-9]/g, "_")}`;
  }

  // The physical table name; cloudgear sets it in functions that use the table, so set it yourself to run locally.
  get tableName(): string {
    const value = process.env[Table.envVarFor(this.name)];
    if (!value) throw new Error(`${Table.envVarFor(this.name)} is not set; cloudgear sets it in deployed functions that use table "${this.name}"`);
    return value;
  }

  async get(key: TableKey): Promise<Item | undefined> {
    const checked = this.checkedKey(key);
    return timed("table", `${this.provider} get ${this.name}`, async () => (await this.driver()).get(checked));
  }

  // Resolves false, and writes nothing, when ifNotExists is set and the key is taken.
  async put(item: Item, options: { ifNotExists?: boolean } = {}): Promise<boolean> {
    this.checkedKey(this.keyOf(item));
    const size = itemBytes(item);
    if (size > MAX_ITEM_BYTES) throw new Error(`The item is ${size} bytes; a table item is at most ${MAX_ITEM_BYTES}`);
    return timed("table", `${this.provider} put ${this.name}`, async () => (await this.driver()).put(item, options.ifNotExists ?? false));
  }

  async delete(key: TableKey): Promise<void> {
    const checked = this.checkedKey(key);
    return timed("table", `${this.provider} delete ${this.name}`, async () => (await this.driver()).delete(checked));
  }

  async query(input: QueryInput): Promise<QueryResult> {
    this.assertKeyValue("partition", input.partition);
    if (input.sortBeginsWith !== undefined && this.options.sortKey === undefined) throw new Error(`Table "${this.name}" has no sort key`);
    if (input.limit !== undefined && (!Number.isInteger(input.limit) || input.limit < 1)) throw new Error(`Invalid limit ${input.limit}; use a whole number from 1`);
    if (input.sortBeginsWith !== undefined && (this.options.sortKeyType ?? "string") === "number") throw new Error(`sortBeginsWith needs a string or binary sort key; "${this.options.sortKey}" is a number`);
    if (input.startAfter) {
      this.checkedKey(input.startAfter);
      if (text(input.startAfter.partition) !== text(input.partition)) throw new Error("startAfter is in another partition than the query");
    }
    return timed("table", `${this.provider} query ${this.name}`, async () => (await this.driver()).query(input));
  }

  private keyOf(item: Item): TableKey {
    const { partitionKey, sortKey } = this.options;
    return { partition: item[partitionKey] as KeyValue, ...(sortKey ? { sort: item[sortKey] as KeyValue } : {}) };
  }

  private checkedKey(key: TableKey): TableKey {
    this.assertKeyValue("partition", key.partition);
    if (this.options.sortKey !== undefined) this.assertKeyValue("sort", key.sort);
    else if (key.sort !== undefined) throw new Error(`Table "${this.name}" has no sort key`);
    return key;
  }

  private assertKeyValue(which: "partition" | "sort", value: unknown): void {
    const type = (which === "partition" ? this.options.partitionKeyType : this.options.sortKeyType) ?? "string";
    const ok = type === "string" ? typeof value === "string" && value.length > 0 : type === "number" ? typeof value === "number" && Number.isFinite(value) : value instanceof Uint8Array && value.length > 0;
    if (!ok) throw new Error(`The ${which} key of table "${this.name}" must be a${type === "number" ? " finite number" : type === "binary" ? " non-empty binary value" : " non-empty string"}`);
  }

  private driver(): Promise<TableDriver> {
    this.driverPromise ??= createTableDriver(this.provider, { tableName: this.tableName, schema: { partitionKey: this.options.partitionKey, ...(this.options.sortKey ? { sortKey: this.options.sortKey } : {}) }, ...(this.options.region ? { region: this.options.region } : {}) }).catch((error) => {
      this.driverPromise = undefined;
      throw error;
    });
    return this.driverPromise;
  }
}
