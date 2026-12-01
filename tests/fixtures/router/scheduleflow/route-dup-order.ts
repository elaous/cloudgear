import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items", items, { schedule: [{ cron: cron`1 * * * *`, query: { z: "1", a: "2" } }, { cron: cron`2 * * * *` }, { cron: cron`3 * * * *`, query: { m: "1" } }] });
