import { FunctionRouter, response, VercelResponse } from "@cloudgear/functions";

import { DNS } from "@cloudgear/dns";
import { Cert } from "@cloudgear/cdn";
export async function items(input: { id: string }) {
  return input;
}
export async function other() {
  return {};
}

const dns = new DNS("aws", "api.example.com");
const cert = new Cert("aws", dns);
new FunctionRouter("aws", { cert, authenticate: async () => ({}) }).url("GET", "/a/{id}", items, { public: true }).url("GET", "/b", other, { name: "b" }).url("GET", "/c", other, { public: true, name: "c" });
