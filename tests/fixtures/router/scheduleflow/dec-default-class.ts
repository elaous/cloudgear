import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

export default class {
  @schedule(cron`0 12 * * *`)
  static async run() { return {}; }
}
new FunctionRouter("aws").url("GET", "/items", items);
