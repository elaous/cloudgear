import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

export const Jobs = class {
  @schedule(cron`0 3 * * *`)
  static async nightly() { return {}; }
};
new FunctionRouter("aws").url("GET", "/items", items);
