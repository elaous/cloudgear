import { FunctionRouter } from "@cloudgear/functions";
import { BlobStoreWebSite } from "@cloudgear/blob";

export async function items() {
  return {};
}

const site = new BlobStoreWebSite("aws", "://siteflow-bucket", { path: "web", region: "eu-west-1", files: { dir: "./dist" } });
new FunctionRouter("aws").url("GET", "/items", items);
