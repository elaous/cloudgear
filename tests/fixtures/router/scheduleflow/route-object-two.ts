import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items", items, { schedule: [{ cron: cron`0 12 * * *`, query: { a: "1" } }, { cron: cron`0 12 * * *`, query: { a: "1" } }, { cron: cron`0 12 * * *` }, cron`0 12 * * *`] });
