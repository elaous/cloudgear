import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "orders" });
export async function emit() { return bus.publish("order.created", {}); }
new FunctionRouter("aws").url("GET", "/emit", emit);
