import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export async function items() {
  return {};
}

import { BlobStore, permissions, policy } from "@cloudgear/blob";
const data = new BlobStore("aws", "://scheduleflow-data");
export class Jobs {
  @schedule(cron`0 3 * * *`)
  @policy(data, { permissions: [permissions.Get] })
  static async nightly() { return data.getText("x"); }
}
new FunctionRouter("aws").url("GET", "/items", items);
