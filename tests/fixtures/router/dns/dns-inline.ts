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

const cert = new Cert("aws", new DNS("aws", "api.example.com"));
new FunctionRouter("aws", { cert }).url("GET", "/items", items);
