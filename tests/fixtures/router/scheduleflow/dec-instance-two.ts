import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

class Jobs {
  @schedule(cron`0 3 * * *`)
  async nightly() { return {}; }
}
export const one = new Jobs();
export const two = new Jobs();
new FunctionRouter("aws").url("GET", "/items", items);
