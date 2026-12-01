import { FunctionRouter } from "@cloudgear/functions";
import { Database } from "@cloudgear/database";
import { Registry } from "@cloudgear/registry";
import { Stream } from "@cloudgear/stream";

export async function items() {
  return {};
}

new Database("neon", "main", { ...{ postgres: 16 } });
new FunctionRouter("aws").url("GET", "/items", items);
