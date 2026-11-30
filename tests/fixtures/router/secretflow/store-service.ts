import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new SecretStore("aws", { service: "secretsmanager", region: "eu-west-1", kmsKey: "alias/app" });
const app = store.path("/app");
new FunctionRouter("aws").url("GET", "/items", items);
