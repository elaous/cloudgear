import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

class J {
  @schedule(cron`0 12 * * *`)
  constructor() {}
}
export const j = new J();
new FunctionRouter("aws").url("GET", "/items", items);
