import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

import { cron, schedule } from "@cloudgear/functions";
const bus = new EventBus("aws", { name: "orders" });
export class Handlers {
  @on(bus.event("a"))
  @schedule(cron`0 3 * * *`)
  static async both() { return {}; }
}
new FunctionRouter("aws").url("GET", "/items", items);
