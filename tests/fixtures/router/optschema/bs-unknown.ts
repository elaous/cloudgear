import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new BlobStore("aws", "://optschema-unknown", { options: { bogus: 1 } });
export async function reads() {
  return store.get("a");
}
new FunctionRouter("aws").url("GET", "/items", reads);
