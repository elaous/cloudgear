import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const app = store.path("/app");
new FunctionRouter("aws", { env: [app({ SAME: "a" }), app({ SAME: "a" })] }).url("GET", "/items", items);
