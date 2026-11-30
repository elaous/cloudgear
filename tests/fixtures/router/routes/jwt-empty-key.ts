import { FunctionRouter, jwtAuth } from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

const dns = new DNS("aws", "api.example.com");
const cert = new Cert("aws", dns);
export async function items() { return {}; }
new FunctionRouter("aws", { cert, authenticate: jwtAuth({ issuer: "https://x", "": 1 }) }).url("GET", "/items", items);
