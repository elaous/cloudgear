import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws");
export async function emit() { return bus.publish("thing.happened", {}); }
new FunctionRouter("aws").url("GET", "/emit", emit);
