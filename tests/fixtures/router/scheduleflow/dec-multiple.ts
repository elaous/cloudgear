import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

export class Jobs {
  @schedule(cron`0 3 * * *`)
  @schedule([cron`0 4 * * *`, { cron: cron`0 5 * * *`, query: { k: "v" } }])
  static async nightly() { return {}; }
}
new FunctionRouter("aws").url("GET", "/items", items);
