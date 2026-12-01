import { FunctionRouter } from "@cloudgear/functions";
import { Database } from "@cloudgear/database";
import { Registry } from "@cloudgear/registry";
import { Stream } from "@cloudgear/stream";

export async function items() {
  return {};
}

new Database("neon", "b");
new Database("neon", "a", { postgres: 17 });
new FunctionRouter("aws").url("GET", "/items", items);
