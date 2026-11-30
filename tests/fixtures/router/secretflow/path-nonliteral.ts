import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const app = store.path("/app");
const p = store.path(someName());
declare function someName(): string;
export async function bad() { return p("X"); }
new FunctionRouter("aws").url("GET", "/items", bad);
