import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const app = store.path("/app");
export async function second() { return {}; }
new FunctionRouter("aws", { env: app(["SHARED"]) }).url("GET", "/items", items).url("GET", "/second", second, { env: app(["ONLY_SECOND"]) });
