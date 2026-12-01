import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

export class Jobs {
  @schedule(cron`0 3 * * *`)
  static async nightly() { return {}; }
}
new FunctionRouter("aws").url("GET", "/jobs", Jobs.nightly, { schedule: cron`0 4 * * *` });
