import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new BlobStore("aws", "://optschema-index-ok", { options: { index_document: "index.html" } });
export async function reads() {
  return store.get("a");
}
new FunctionRouter("aws").url("GET", "/items", reads);
