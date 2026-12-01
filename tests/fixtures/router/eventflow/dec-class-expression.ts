import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

const bus = new EventBus("aws", { name: "orders" });
export const Handlers = class {
  @on(bus.event("a"))
  static async created() { return {}; }
};
new FunctionRouter("aws").url("GET", "/items", items);
