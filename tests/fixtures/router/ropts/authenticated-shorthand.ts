import { FunctionRouter } from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}
export async function reads() {
  return { v: process.env.OPT_VALUE, w: process.env.OTHER_VALUE };
}

const authenticated = "none";
new FunctionRouter("aws", { authenticated }).url("GET", "/items", items);
