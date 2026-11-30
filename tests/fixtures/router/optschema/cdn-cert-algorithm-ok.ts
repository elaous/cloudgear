import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const dns = new DNS("aws", "assets.example.com");
const cert = new Cert("aws", dns, { options: { key_algorithm: "EC_prime256v1" } });
const files = new BlobStore("aws", "://optschema-cdn-cert-algorithm-ok");
new FunctionRouter("aws").url("GET", "/items", items);
new CDN("aws", cert, { bucket: files });
