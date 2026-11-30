import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

new FunctionRouter("aws", { functionOptions: { "env.API_TOKEN": "x", "env.Db_Password": "y", "env.PLAIN": "z" } }).url("GET", "/items", items);
