import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const app = store.path("/app");
new FunctionRouter("aws", { env: app({ 7: "a" }) }).url("GET", "/items", items);
