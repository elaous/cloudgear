import { FunctionRouter } from "@cloudgear/functions";
import { BlobStoreWebSite } from "@cloudgear/blob";

export async function items() {
  return {};
}

const site = new BlobStoreWebSite("azure", "://siteflow-bucket", {});
new FunctionRouter("aws").url("GET", "/items", items);
