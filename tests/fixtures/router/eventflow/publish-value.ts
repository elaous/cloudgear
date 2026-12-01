import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "orders" });
function take(x: unknown) { return x; }
export async function emit() { return take(bus); }
new FunctionRouter("aws").url("GET", "/emit", emit);
