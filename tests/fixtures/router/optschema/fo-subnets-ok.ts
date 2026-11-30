import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

new FunctionRouter("aws", { functionOptions: { vpc: "default", subnets: "subnet-0123456789abcdef0,subnet-0123456789abcdef1", security_groups: "sg-0123456789abcdef0" } }).url("GET", "/items", items);
