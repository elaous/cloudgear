import { FunctionRouter } from "@cloudgear/functions";
import { Database } from "@cloudgear/database";
import { Registry } from "@cloudgear/registry";
import { Stream } from "@cloudgear/stream";

export async function items() {
  return {};
}

new Stream("aws", "a", { shards: 5e-7 });
new FunctionRouter("aws").url("GET", "/items", items);
