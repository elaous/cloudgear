import { FunctionRouter } from "@cloudgear/functions";
import { BlobStoreWebSite } from "@cloudgear/blob";

export async function items() {
  return {};
}

const site = new BlobStoreWebSite("aws", "://siteflow-bucket", { cors: [{ origins: ["https://example.com", "*"], methods: ["GET", "HEAD"], headers: ["x-a"], exposeHeaders: ["etag"], maxAgeSeconds: 600 }] });
new FunctionRouter("aws").url("GET", "/items", items);
