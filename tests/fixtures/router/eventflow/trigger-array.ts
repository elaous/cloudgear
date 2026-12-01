import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "orders" });
new FunctionRouter("aws").url("GET", "/items", items, { on: [bus.event("a"), bus.event({ type: "b" }), bus.event("a"), bus.event({ type: "a", source: "s" })] });
