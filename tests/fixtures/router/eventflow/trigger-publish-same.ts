import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "orders" });
export async function both() { return bus.publish("t", {}); }
new FunctionRouter("aws").url("GET", "/both", both, { on: bus.event("t") });
