import { FunctionRouter } from "@cloudgear/functions";
import { Database } from "@cloudgear/database";
import { Registry } from "@cloudgear/registry";
import { Stream } from "@cloudgear/stream";

export async function items() {
  return {};
}

new Database("neon", "a", { 0x10: 1 });
new FunctionRouter("aws").url("GET", "/items", items);
