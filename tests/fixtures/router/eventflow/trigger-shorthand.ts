import { FunctionRouter } from "@cloudgear/functions";
import { EventBus } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "orders" });
const on = bus.event("order.created");
new FunctionRouter("aws").url("GET", "/items", items, { on });
