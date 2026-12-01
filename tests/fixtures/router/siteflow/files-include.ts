import { FunctionRouter } from "@cloudgear/functions";
import { BlobStoreWebSite } from "@cloudgear/blob";

export async function items() {
  return {};
}

const site = new BlobStoreWebSite("aws", "://siteflow-bucket", { files: { dir: "./dist", include: ["**/*.js", "*.html", "assets/**"] } });
new FunctionRouter("aws").url("GET", "/items", items);
