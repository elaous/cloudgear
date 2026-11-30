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
const router = new FunctionRouter("aws").url("GET", "/items/{a}", items).url("POST", "/items/{b}", other);
new CDN("aws", cert, { router });
