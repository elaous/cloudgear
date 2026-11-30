import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new BlobStore("aws", "://optschema-error-ok", { options: { error_document: "errors/404.html" } });
export async function reads() {
  return store.get("a");
}
new FunctionRouter("aws").url("GET", "/items", reads);
