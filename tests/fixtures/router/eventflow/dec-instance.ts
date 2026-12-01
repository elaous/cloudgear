import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "orders" });
class Handlers {
  @on(bus.event("order.created"))
  async created() { return {}; }
}
export const handlers = new Handlers();
new FunctionRouter("aws").url("GET", "/items", items);
