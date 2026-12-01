import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items", items, { on: "order.created" });
