import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const b = new EventBus("aws", { name: "b" });
const a = new EventBus("aws", { name: "a" });
const d = new EventBus("aws");
export async function emit() { await b.publish("t", {}); await a.publish("t", {}); return d.publish("t", {}); }
new FunctionRouter("aws").url("GET", "/emit", emit);
