import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items", items, { schedule: [cron`0 12 * * *`, , cron`0 13 * * *`] });
