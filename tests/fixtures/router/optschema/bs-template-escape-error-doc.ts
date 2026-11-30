import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

export async function items() {
  return {};
}

const data = new BlobStore("aws", "://optschema-tpl", { options: { error_document: `\/x` } });
export async function reads() { return data.get("a"); }
new FunctionRouter("aws").url("GET", "/items", reads);
