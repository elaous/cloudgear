import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const a = new EventBus("aws", { name: "x" });
const b = new EventBus("aws", { name: "x" });
export async function emit() { return a.publish("t", {}); }
new FunctionRouter("aws").url("GET", "/emit", emit);
