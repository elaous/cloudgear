import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

new FunctionRouter("aws", { functionOptions: { "env.b": "1", "env.A": "2", tracing: "Active", ephemeral_storage_mb: 600, "env.a_b": "3", "env.AB": "4" } }).url("GET", "/items", items);
