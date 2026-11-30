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

const files = new BlobStore("aws", "://sub-files");
const dns = new DNS("gandi", "*.sub.example.com");
const cert = new Cert("aws", dns);
new FunctionRouter("aws").url("GET", "/items", items);
new CDN("aws", cert, { bucket: files, domain: "a.sub.example.com" });
