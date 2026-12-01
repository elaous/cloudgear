import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "orders" });
export class Handlers {
  @on(bus.event("a"))
  static async created() { return bus.publish("b", {}); }
}
new FunctionRouter("aws").url("GET", "/items", items);
