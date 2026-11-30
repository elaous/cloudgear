import { FunctionRouter } from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}
export async function reads() {
  return { v: process.env.OPT_VALUE, w: process.env.OTHER_VALUE };
}

const dns = new DNS("aws", "api.example.com");
const cert = new Cert("aws", dns);
new FunctionRouter("aws", { cert, authenticate: async () => ({}) }).url("GET", "/items", items).url("POST", "/other", reads);
