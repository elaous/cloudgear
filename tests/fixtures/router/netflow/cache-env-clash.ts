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

const a = new Cache("aws", "a-b");
const b = new Cache("aws", "a_b");
new FunctionRouter("aws").url("GET", "/items", items);
