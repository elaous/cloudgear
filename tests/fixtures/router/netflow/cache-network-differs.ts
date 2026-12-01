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

const a = new Network("aws", { vpc: "vpc-0123456789abcdef0" });
const b = new Network("aws", { vpc: "vpc-0123456789abcdef1" });
const cache = new Cache("aws", "c", { network: b });
export async function use() { return cache.host; }
new FunctionRouter("aws", { network: a }).url("GET", "/use", use);
