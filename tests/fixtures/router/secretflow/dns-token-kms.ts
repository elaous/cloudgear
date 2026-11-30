import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const store = new SecretStore("aws", { kmsKey: "alias/dns", region: "eu-west-1" });
const dns = new DNS("gandi", "api.example.com", { token: store.path("/dns")("GANDI_TOKEN") });
const cert = new Cert("aws", dns);
new FunctionRouter("aws", { cert }).url("GET", "/items", items);
