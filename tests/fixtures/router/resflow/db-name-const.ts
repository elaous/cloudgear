import { FunctionRouter } from "@cloudgear/functions";
import { Database } from "@cloudgear/database";
import { Registry } from "@cloudgear/registry";
import { Stream } from "@cloudgear/stream";

export async function items() {
  return {};
}

const n = "fromconst";
new Database("neon", n);
new FunctionRouter("aws").url("GET", "/items", items);
