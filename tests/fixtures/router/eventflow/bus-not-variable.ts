import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

new EventBus("aws", { name: "x" });
new FunctionRouter("aws").url("GET", "/items", items);
