import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

export class Jobs {
  @schedule(cron`0 3 * * *`)
  static async nightly() { return {}; }
}
export const JobsNightly = async () => ({});
export async function Jobs_nightly() { return {}; }
new FunctionRouter("aws").url("GET", "/a", Jobs.nightly).url("GET", "/b", JobsNightly);
