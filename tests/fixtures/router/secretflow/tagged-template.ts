import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const app = store.path("/app");
export async function f() { return store.path`/a`("X"); }
new FunctionRouter("aws").url("GET", "/f", f);
