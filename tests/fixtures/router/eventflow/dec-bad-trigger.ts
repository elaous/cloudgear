import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

export async function items() {
  return {};
}

export class Handlers {
  @on("a")
  static async created() { return {}; }
}
new FunctionRouter("aws").url("GET", "/items", items);
