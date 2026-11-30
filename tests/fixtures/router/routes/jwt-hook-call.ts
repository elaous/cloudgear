import { FunctionRouter, jwtAuth } from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

const dns = new DNS("aws", "api.example.com");
const cert = new Cert("aws", dns);
export async function items() { return {}; }
export async function open() { return {}; }

function myAuth() { return async () => ({}); }
new FunctionRouter("aws", { cert, authenticate: myAuth() }).url("GET", "/items", items);
