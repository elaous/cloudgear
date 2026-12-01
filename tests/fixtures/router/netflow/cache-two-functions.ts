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

const cache = new Cache("aws", "c");
export async function a() { return cache.host; }
export async function b() { return cache.port; }
new FunctionRouter("aws").url("GET", "/a", a).url("GET", "/b", b).url("GET", "/items", items);
