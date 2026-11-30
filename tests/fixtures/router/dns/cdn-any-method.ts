import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}
export async function other() {
  return {};
}

const dns = new DNS("aws", "api.example.com");
const cert = new Cert("aws", dns);
const router = new FunctionRouter("aws").url("*", "/items", items);
new CDN("aws", cert, { router });
