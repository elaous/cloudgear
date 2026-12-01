import { FunctionRouter } from "@cloudgear/functions";
import { Database } from "@cloudgear/database";
import { Registry } from "@cloudgear/registry";
import { Stream } from "@cloudgear/stream";

export async function items() {
  return {};
}

new Stream("aws", "events", { mode: "provisioned", shards: 2, retentionHours: 48, allowDestroy: true });
new FunctionRouter("aws").url("GET", "/items", items);
