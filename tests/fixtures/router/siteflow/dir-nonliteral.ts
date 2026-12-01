import { FunctionRouter } from "@cloudgear/functions";
import { BlobStoreWebSite } from "@cloudgear/blob";

export async function items() {
  return {};
}

const d = "./dist";
const site = new BlobStoreWebSite("aws", "://siteflow-bucket", { files: { dir: d } });
new FunctionRouter("aws").url("GET", "/items", items);
