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

const net = new Network("aws", { vpc: "vpc-0123456789abcdef0" });
new FunctionRouter("aws", { network: net, functionOptions: { tracing: "Active" } }).url("GET", "/items", items);
