import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const k = "x";
const dns = new DNS("aws", "a.example.com", { zone: "example.com", [k]: 1 });
const cert = new Cert("aws", dns);
new FunctionRouter("aws", { cert }).url("GET", "/items", items);
