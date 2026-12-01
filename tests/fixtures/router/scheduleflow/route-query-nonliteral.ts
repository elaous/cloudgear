import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

const someValue = "x";
export async function items() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items", items, { schedule: { cron: cron`0 12 * * *`, query: { a: someValue } } });
