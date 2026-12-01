import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

export class Jobs {
  @schedule(cron<number>`0 1 * * *`)
  static async nightly() { return {}; }
}
new FunctionRouter("aws").url("GET", "/items", items);
