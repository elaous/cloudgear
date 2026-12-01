import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

new FunctionRouter("aws").url("GET", "/a", items, { name: "a", schedule: cron`0 1 * * *` }).url("POST", "/a", items, { name: "b", schedule: [cron`0 1 * * *`, cron`0 2 * * *`] });
