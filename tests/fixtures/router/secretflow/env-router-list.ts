import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const app = store.path("/app");
const other = store.path("/other");
new FunctionRouter("aws", { env: [app(["A"]), other(["B"]), store.path("/all/*")] }).url("GET", "/items", items);
