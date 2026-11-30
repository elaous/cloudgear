import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const app = store.path("/app");
export async function bad() { return app("X"); }
const other = store.path("app");
export async function bad2() { return other("X"); }
new FunctionRouter("aws").url("GET", "/items", bad2);
