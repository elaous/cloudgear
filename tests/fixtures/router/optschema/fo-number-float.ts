import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

export async function items() {
  return {};
}

new FunctionRouter("aws", { functionOptions: { ephemeral_storage_mb: 1024.0 } }).url("GET", "/items", items);
