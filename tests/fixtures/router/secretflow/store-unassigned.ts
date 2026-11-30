import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

new SecretStore("aws");
const store = new SecretStore("aws");
const app = store.path("/app");
new FunctionRouter("aws").url("GET", "/items", items);
