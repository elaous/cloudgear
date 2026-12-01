import { FunctionRouter } from "@cloudgear/functions";
import { BlobStoreWebSite } from "@cloudgear/blob";

export async function items() {
  return {};
}

const site = new BlobStoreWebSite("aws", "://siteflow-bucket", { files: { dir: "./dist", cacheControl: [{ match: "assets/**", value: "public, max-age=31536000, immutable" }, { match: "*.html", value: "no-cache" }] } });
new FunctionRouter("aws").url("GET", "/items", items);
