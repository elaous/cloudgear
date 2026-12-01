import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items", items, { schedule: { cron: cron`0 12 * * *`, query: { b: "2", a: "1", "c.d": "x/y:z-1_2" } } });
