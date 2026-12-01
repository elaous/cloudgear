import { FunctionRouter } from "@cloudgear/functions";
import { Network } from "@cloudgear/network";
import { Cache } from "@cloudgear/cache";
import { Instance } from "@cloudgear/instance";

export async function items() {
  return {};
}
export async function other() {
  return {};
}

new Instance("aws", "a.b");
new Instance("aws", "a-b");
new FunctionRouter("aws").url("GET", "/items", items);
