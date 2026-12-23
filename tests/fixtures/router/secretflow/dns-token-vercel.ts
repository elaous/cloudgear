import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new SecretStore("aws");
const app = store.path("/app");
const dns = new DNS("vercel", "api.example.com", { token: app("VERCEL_TOKEN") });
const cert = new Cert("aws", dns);
new FunctionRouter("aws", { cert }).url("GET", "/items", items);
