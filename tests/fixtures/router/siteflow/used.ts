import { FunctionRouter } from "@cloudgear/functions";
import { BlobStoreWebSite } from "@cloudgear/blob";

export async function items() {
  return {};
}

const site = new BlobStoreWebSite("aws", "://siteflow-bucket", { files: { dir: "./dist" } });
export async function reads() { return site.getText("index.html"); }
new FunctionRouter("aws").url("GET", "/items", items).url("GET", "/r", reads);
