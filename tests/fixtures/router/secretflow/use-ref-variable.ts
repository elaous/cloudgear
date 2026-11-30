import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const ref = store.path("/app")("API_KEY");
export async function f() { return ref; }
new FunctionRouter("aws").url("GET", "/items", f);
