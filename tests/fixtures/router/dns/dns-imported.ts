import { FunctionRouter } from "@cloudgear/functions";
import { CDN } from "@cloudgear/cdn";
import { cert, bucket } from "./dns-lib";

export async function items() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items", items);
new CDN("aws", cert, { bucket });
