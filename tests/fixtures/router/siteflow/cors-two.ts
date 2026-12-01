import { FunctionRouter } from "@cloudgear/functions";
import { BlobStoreWebSite } from "@cloudgear/blob";

export async function items() {
  return {};
}

const site = new BlobStoreWebSite("aws", "://siteflow-bucket", { cors: [{ origins: ["https://a.example"], methods: ["GET"] }, { origins: ["https://*.example.org"], methods: ["PUT", "POST", "DELETE"] }] });
new FunctionRouter("aws").url("GET", "/items", items);
