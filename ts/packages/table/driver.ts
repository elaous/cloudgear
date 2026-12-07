export type TableProvider = "aws";

export type KeyValue = string | number | Uint8Array;
export type Item = Record<string, unknown>;

export interface TableKey {
  partition: KeyValue;
  sort?: KeyValue;
}

export interface QueryInput {
  partition: KeyValue;
  sortBeginsWith?: string;
  limit?: number;
  descending?: boolean;
  startAfter?: TableKey;
}

export interface QueryResult {
  items: Item[];
  // Pass as startAfter for the next page; absent on the last page.
  next?: TableKey;
}

export interface TableSchema {
  partitionKey: string;
  sortKey?: string;
}

export interface TableDriver {
  get(key: TableKey): Promise<Item | undefined>;
  // With ifNotExists, resolves false when an item with the key exists.
  put(item: Item, ifNotExists: boolean): Promise<boolean>;
  delete(key: TableKey): Promise<void>;
  query(input: QueryInput): Promise<QueryResult>;
}

export interface TableDriverOptions {
  // The physical table name.
  tableName: string;
  schema: TableSchema;
  region?: string;
}

export type TableDriverFactory = (options: TableDriverOptions) => TableDriver | Promise<TableDriver>;

const factories = new Map<string, TableDriverFactory>();

export function registerTableDriver(provider: TableProvider, factory: TableDriverFactory): void {
  factories.set(provider, factory);
}

export async function createTableDriver(provider: TableProvider, options: TableDriverOptions): Promise<TableDriver> {
  if (process.env.CLOUDGEAR_TABLE_DRIVER === "memory") return (await import("./drivers/memory")).createMemoryTableDriver(options);
  let factory = factories.get(provider);
  if (!factory) {
    if (provider !== "aws") throw new Error(`No table driver for "${provider}"; register one with registerTableDriver()`);
    factory = (await import("./drivers/dynamodb")).createDynamoDbDriver;
    factories.set(provider, factory);
  }
  return factory(options);
}
