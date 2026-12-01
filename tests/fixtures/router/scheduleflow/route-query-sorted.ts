import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items", items, { schedule: { cron: cron`0 12 * * *`, query: { B: "1", a: "2", _x: "3", "10": "4" } } });
