import { FunctionRouter, jwtAuth } from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

const dns = new DNS("aws", "api.example.com");
const cert = new Cert("aws", dns);
export async function items() { return {}; }
export async function open() { return {}; }

const router = new FunctionRouter("aws", { authenticate: jwtAuth({ issuer: "https://i.example.com", header: "x-auth-token" }) }).url("GET", "/items", items);
new CDN("aws", cert, { router });
