import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

export async function items() {
  return {};
}

new FunctionRouter("aws", { functionOptions: { ephemeral_storage_mb: 1e3 } }).url("GET", "/items", items);
