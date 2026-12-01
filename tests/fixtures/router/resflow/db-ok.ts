import { FunctionRouter } from "@cloudgear/functions";
import { Database } from "@cloudgear/database";
import { Registry } from "@cloudgear/registry";
import { Stream } from "@cloudgear/stream";

export async function items() {
  return {};
}

new Database("neon", "main", { region: "aws-us-east-1", postgres: 16, allowDestroy: true });
new FunctionRouter("aws").url("GET", "/items", items);
