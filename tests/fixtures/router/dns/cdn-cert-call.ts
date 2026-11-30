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

const files = new BlobStore("aws", "://f-bucket");
new FunctionRouter("aws").url("GET", "/items", items);
new CDN("aws", new Cert("aws", new DNS("aws", "assets.example.com")), { bucket: files });
