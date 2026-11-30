import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const app = store.path("/app");
const makeClient = (key: unknown) => ({ get: () => key });
const { get } = makeClient(app("API_KEY"));
export async function f() { return get; }
new FunctionRouter("aws").url("GET", "/f", f);
