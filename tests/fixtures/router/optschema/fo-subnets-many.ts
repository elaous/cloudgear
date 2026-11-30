import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

new FunctionRouter("aws", { functionOptions: { vpc: "default", subnets: "subnet-00000001,subnet-00000002,subnet-00000003,subnet-00000004,subnet-00000005,subnet-00000006,subnet-00000007,subnet-00000008,subnet-00000009,subnet-0000000a,subnet-0000000b,subnet-0000000c,subnet-0000000d,subnet-0000000e,subnet-0000000f,subnet-00000010,subnet-00000011" } }).url("GET", "/items", items);
