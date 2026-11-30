import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const dns = new DNS("aws", "assets.example.com");
const cert = new Cert("aws", dns);
const files = new BlobStore("aws", "://optschema-cdn-web-acl-arn");
new FunctionRouter("aws").url("GET", "/items", items);
new CDN("aws", cert, { bucket: files, webAcl: "arn:aws:wafv2:us-east-1:123456789012:global/webacl/main/12345678-1234-1234-1234-123456789012" });
