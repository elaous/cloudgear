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

const dns = new DNS("aws", "assets.example.com");
const cert = new Cert("aws", dns);
const files = new BlobStore("aws", "://f-bucket");
new FunctionRouter("aws").url("GET", "/items", items);
new CDN("aws", cert, { bucket: files, webAcl: true, options: { web_acl: "true" } });
