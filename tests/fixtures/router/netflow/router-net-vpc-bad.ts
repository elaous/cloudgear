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

const net = new Network("aws", { vpc: "vpc-xyz" });
new FunctionRouter("aws", { network: net }).url("GET", "/items", items);
