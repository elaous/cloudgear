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
const two = new Cert("aws", dns);
const first = new Cert("aws", dns);
new FunctionRouter("aws", { cert: first }).url("GET", "/items", items);
