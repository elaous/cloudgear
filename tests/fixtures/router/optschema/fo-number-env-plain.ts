import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

export async function items() {
  return {};
}

new FunctionRouter("aws", { functionOptions: { "env.A": 15 } }).url("GET", "/items", items);
