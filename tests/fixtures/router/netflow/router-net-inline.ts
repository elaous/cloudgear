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

new FunctionRouter("aws", { network: new Network("aws", { vpc: "vpc-0123456789abcdef0" }) }).url("GET", "/items", items);
