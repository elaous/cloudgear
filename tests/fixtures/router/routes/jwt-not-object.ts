import { FunctionRouter, jwtAuth } from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

const dns = new DNS("aws", "api.example.com");
const cert = new Cert("aws", dns);
export async function items() { return {}; }
export async function open() { return {}; }

const settings = { issuer: "https://i.example.com" };
new FunctionRouter("aws", { cert, authenticate: jwtAuth(settings) }).url("GET", "/items", items);
