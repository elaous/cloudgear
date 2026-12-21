import { FunctionRouter, jwtAuth } from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

const apiDns = new DNS("gandi", "api.example.com", { zone: "example.com" });
const cert = new Cert("aws", apiDns);

export async function items() {
  return {};
}
export async function hook() {
  return {};
}

const router = new FunctionRouter("aws", { authenticate: jwtAuth({ issuer: "https://login.example.com", header: "x-auth-token" }) })
  .url("GET", "/items", items)
  .url("POST", "/hook", hook, { authenticated: "none" });
new CDN("aws", cert, { router });
