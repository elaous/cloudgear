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

const net = new Network("aws", { vpc: "vpc-0123456789abcdef0", subnets: ["subnet-0123456789abcdef0"] });
const cache = new Cache("aws", "c", { network: net });
export async function use() { return cache.host; }
new FunctionRouter("aws").url("GET", "/use", use);
