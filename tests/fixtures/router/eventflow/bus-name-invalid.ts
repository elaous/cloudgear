import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "bad name" });
new FunctionRouter("aws").url("GET", "/items", items);
