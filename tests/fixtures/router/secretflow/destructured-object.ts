import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const app = store.path("/app");
const { token } = { token: app("TOK") };
export async function f() { return token; }
new FunctionRouter("aws").url("GET", "/f", f);
