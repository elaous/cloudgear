import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items", items, { schedule: [cron`*/5 * * * *`, cron`0 0 1 * *`, cron`0 0 1 * *`] });
