import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

new FunctionRouter("aws", { functionOptions: { ephemeral_storage_mb: "99999999999999999999" } }).url("GET", "/items", items);
