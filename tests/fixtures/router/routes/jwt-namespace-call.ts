import * as fns from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";

const dns = new DNS("aws", "api.example.com");
const cert = new Cert("aws", dns);
export async function items() { return {}; }
new fns.FunctionRouter("aws", { cert, authenticate: fns.jwtAuth({ issuer: "https://i.example.com" }) }).url("GET", "/items", items);
