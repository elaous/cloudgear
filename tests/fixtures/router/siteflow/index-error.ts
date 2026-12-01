import { FunctionRouter } from "@cloudgear/functions";
import { BlobStoreWebSite } from "@cloudgear/blob";

export async function items() {
  return {};
}

const site = new BlobStoreWebSite("aws", "://siteflow-bucket", { indexDocument: "home.html", errorDocument: "404.html", files: { dir: "./dist" } });
new FunctionRouter("aws").url("GET", "/items", items);
