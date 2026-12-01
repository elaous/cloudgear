import { FunctionRouter } from "@cloudgear/functions";
import { BlobStoreWebSite } from "@cloudgear/blob";

export async function items() {
  return {};
}

const site = new BlobStoreWebSite("aws", "://siteflow-bucket", { cors: [{ origins: ["*"], methods: ["GET"], maxAgeSeconds: 99999999 }] });
new FunctionRouter("aws").url("GET", "/items", items);
