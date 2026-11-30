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
const bucket = new BlobStore("aws", "://assets-bucket", { path: "public" });
const wide = new BlobStore("aws", "://assets-bucket");
export async function reader() {
  return wide.get("public/a.txt");
}
export async function writer() {
  return wide.put("private/a.txt", "x");
}
new FunctionRouter("aws").url("GET", "/r", reader).url("PUT", "/w", writer);
new CDN("aws", cert, { bucket });
