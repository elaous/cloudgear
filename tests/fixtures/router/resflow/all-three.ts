import { FunctionRouter } from "@cloudgear/functions";
import { Database } from "@cloudgear/database";
import { Registry } from "@cloudgear/registry";
import { Stream } from "@cloudgear/stream";

export async function items() {
  return {};
}

new Stream("aws", "s");
new Registry("aws", "reg");
new Database("neon", "d");
new FunctionRouter("aws").url("GET", "/items", items);
