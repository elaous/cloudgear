import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "orders" });
const alias = bus;
export async function emit() { return alias.publish("t", {}); }
new FunctionRouter("aws").url("GET", "/emit", emit);
