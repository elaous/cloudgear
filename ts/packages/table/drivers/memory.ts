import type { Item, KeyValue, QueryInput, QueryResult, TableDriver, TableDriverOptions, TableKey } from "../driver";

const stores = new Map<string, Map<string, Item>>();

const text = (value: KeyValue | undefined): string => (value instanceof Uint8Array ? `b:${Buffer.from(value).toString("hex")}` : `${typeof value}:${value}`);
const bytes = (value: KeyValue): Uint8Array => (value instanceof Uint8Array ? value : new TextEncoder().encode(String(value)));
const compare = (a: KeyValue, b: KeyValue): number => (typeof a === "number" && typeof b === "number" ? a - b : Buffer.compare(bytes(a), bytes(b)));
const defined = (item: Item): Item => structuredClone(Object.fromEntries(Object.entries(item).filter(([, v]) => v !== undefined)));

export class MemoryTableDriver implements TableDriver {
  private readonly items: Map<string, Item>;

  constructor(private readonly options: TableDriverOptions) {
    if (!stores.has(options.tableName)) stores.set(options.tableName, new Map());
    this.items = stores.get(options.tableName)!;
  }

  private id(key: TableKey): string {
    return `${text(key.partition)}|${this.options.schema.sortKey ? text(key.sort) : ""}`;
  }

  private keyOf(item: Item): TableKey {
    const { partitionKey, sortKey } = this.options.schema;
    return { partition: item[partitionKey] as KeyValue, ...(sortKey ? { sort: item[sortKey] as KeyValue } : {}) };
  }

  async get(key: TableKey) {
    const item = this.items.get(this.id(key));
    return item && structuredClone(item);
  }

  async put(item: Item, ifNotExists: boolean) {
    const id = this.id(this.keyOf(item));
    if (ifNotExists && this.items.has(id)) return false;
    this.items.set(id, defined(item));
    return true;
  }

  async delete(key: TableKey) {
    this.items.delete(this.id(key));
  }

  async query(input: QueryInput): Promise<QueryResult> {
    const { partitionKey, sortKey } = this.options.schema;
    let rows = [...this.items.values()].filter((item) => text(item[partitionKey] as KeyValue) === text(input.partition));
    if (sortKey) rows.sort((a, b) => compare(a[sortKey] as KeyValue, b[sortKey] as KeyValue));
    if (input.sortBeginsWith !== undefined && sortKey) rows = rows.filter((item) => typeof item[sortKey] === "string" && (item[sortKey] as string).startsWith(input.sortBeginsWith!));
    if (input.descending) rows.reverse();
    if (input.startAfter && sortKey) {
      const after = input.startAfter.sort as KeyValue;
      rows = rows.filter((item) => (input.descending ? compare(item[sortKey] as KeyValue, after) < 0 : compare(item[sortKey] as KeyValue, after) > 0));
    }
    const limit = input.limit ?? rows.length;
    const page = rows.slice(0, limit);
    const last = page.at(-1);
    return { items: page.map((item) => structuredClone(item)), ...(input.limit !== undefined && page.length === limit && last ? { next: this.keyOf(last) } : {}) };
  }
}

export const resetMemoryTables = (): void => stores.clear();

export const createMemoryTableDriver = (options: TableDriverOptions): MemoryTableDriver => new MemoryTableDriver(options);
