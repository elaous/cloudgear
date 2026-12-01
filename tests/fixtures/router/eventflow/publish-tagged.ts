import { FunctionRouter } from "@cloudgear/functions";
import { EventBus } from "@cloudgear/events";

const bus = new EventBus("aws", { name: "o" });
export async function p() {
  bus.publish`x`;
  return {};
}
new FunctionRouter("aws").url("GET", "/items", p);
