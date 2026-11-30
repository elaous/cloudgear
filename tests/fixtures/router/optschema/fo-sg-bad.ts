import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

new FunctionRouter("aws", { functionOptions: { vpc: "default", security_groups: "sg-1" } }).url("GET", "/items", items);
