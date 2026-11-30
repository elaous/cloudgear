import { FunctionRouter } from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}

const dns = new DNS("aws", "api.example.com");
const cert = new Cert("aws", dns);
const api = new FunctionRouter("aws").url("GET", "/items", items);
new CDN("aws", cert, { router: api });
