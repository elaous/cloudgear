import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

class Jobs {
  @schedule(cron`0 3 * * *`)
  async nightly() { return {}; }
}
new FunctionRouter("aws").url("GET", "/items", items);
