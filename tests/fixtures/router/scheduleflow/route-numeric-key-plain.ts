import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items", items, { schedule: { 7: 1, cron: cron`0 12 * * *` } });
