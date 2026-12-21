import { FunctionRouter } from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

const apiDns = new DNS("gandi", "api.example.com", { zone: "example.com" });
const cert = new Cert("aws", apiDns);

export async function both() {
  return {};
}

const router = new FunctionRouter("aws")
  .url("POST", "/open", both, { authenticated: "none" })
  .url("GET", "/signed", both);
new CDN("aws", cert, { router });
