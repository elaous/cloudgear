import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const other = { event(t: string) { return t; } };
new FunctionRouter("aws").url("GET", "/items", items, { on: other.event("x") });
