import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "orders" });
const t = "x";
new FunctionRouter("aws").url("GET", "/items", items, { on: bus.event(t) });
