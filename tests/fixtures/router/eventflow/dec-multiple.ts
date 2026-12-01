import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "orders" });
const other = new EventBus("aws", { name: "other" });
export class Handlers {
  @on(bus.event("a"))
  @on([other.event("b"), bus.event({ type: "c", source: "s" })])
  static async both() { return {}; }
}
new FunctionRouter("aws").url("GET", "/items", items);
