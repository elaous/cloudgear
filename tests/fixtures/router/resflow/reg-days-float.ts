import { FunctionRouter } from "@cloudgear/functions";
import { Database } from "@cloudgear/database";
import { Registry } from "@cloudgear/registry";
import { Stream } from "@cloudgear/stream";

export async function items() {
  return {};
}

new Registry("aws", "app", { keepUntaggedDays: 1.5 });
new FunctionRouter("aws").url("GET", "/items", items);
