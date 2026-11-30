import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const app = store.path("/app");
const deep = store.path("/a/b/c/d/e/f/g/h/i/j/k/l/m/n/o");
export async function f() { return deep("X"); }
new FunctionRouter("aws").url("GET", "/items", f);
