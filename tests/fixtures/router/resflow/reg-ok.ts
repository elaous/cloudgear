import { FunctionRouter } from "@cloudgear/functions";
import { Database } from "@cloudgear/database";
import { Registry } from "@cloudgear/registry";
import { Stream } from "@cloudgear/stream";

export async function items() {
  return {};
}

new Registry("aws", "team/app", { scanOnPush: true, immutableTags: false, keepUntaggedDays: 14, allowDestroy: true });
new FunctionRouter("aws").url("GET", "/items", items);
