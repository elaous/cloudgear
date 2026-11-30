import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

export async function items() {
  return {};
}

new FunctionRouter("aws", { functionOptions: { ephemeral_storage_mb: 1_024 } }).url("GET", "/items", items);
