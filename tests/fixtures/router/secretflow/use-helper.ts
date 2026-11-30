import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const app = store.path("/app");
async function helper() { return app("FROM_HELPER"); }
export async function f() { return helper(); }
new FunctionRouter("aws").url("GET", "/items", f);
