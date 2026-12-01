import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "orders" });
const created = bus.event("order.created");
const alias = created;
new FunctionRouter("aws").url("GET", "/items", items, { on: alias });
