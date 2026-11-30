import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const app = store.path("/app");
const env = app(["A"]);
new FunctionRouter("aws", { env }).url("GET", "/items", items, { env: app({ B: "b-name" }) });
