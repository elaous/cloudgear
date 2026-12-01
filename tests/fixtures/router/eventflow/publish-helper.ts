import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "orders" });
async function helper() { return bus.publish("t", {}); }
export async function emit() { return helper(); }
new FunctionRouter("aws").url("GET", "/emit", emit);
