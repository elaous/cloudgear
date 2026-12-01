import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const a = new EventBus("aws", { name: "a.b" });
const b = new EventBus("aws", { name: "a-b" });
export async function emit() { await a.publish("t", {}); return b.publish("t", {}); }
new FunctionRouter("aws").url("GET", "/emit", emit);
