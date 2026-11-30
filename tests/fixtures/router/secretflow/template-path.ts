import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const p = store.path(`/app`);
new FunctionRouter("aws", { env: p(["A"]) }).url("GET", "/items", items);
