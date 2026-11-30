import { FunctionRouter, jwtAuth } from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

const dns = new DNS("aws", "api.example.com");
const cert = new Cert("aws", dns);
export async function items() { return {}; }
export async function open() { return {}; }

new FunctionRouter("aws", { cert, authenticate: jwtAuth({ issuer: "https://i.example.com", audience: ["a", "b"], jwksUri: "https://i.example.com/jwks", clockToleranceSeconds: 30, header: "X-Auth-Token" }) }).url("GET", "/items", items);
