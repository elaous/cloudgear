import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const k = "x";
const dns = new DNS("aws", "www.example.com");
const cert = new Cert("aws", dns);
const site = new BlobStore("aws", "://my-site");
new CDN("aws", cert, { domain: "www.example.com", options: {}, bucket: site, [k]: 1 });
new FunctionRouter("aws").url("GET", "/items", items);
