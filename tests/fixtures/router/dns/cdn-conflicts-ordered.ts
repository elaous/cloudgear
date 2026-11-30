import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";

export async function items() {
  return {};
}
export async function other() {
  return {};
}

const dns = new DNS("aws", "api.example.com");
const cert = new Cert("aws", dns);
export async function a1() { return {}; }
export async function a2() { return {}; }
export async function b1() { return {}; }
export async function b2() { return {}; }
export async function c1() { return {}; }
export async function c2() { return {}; }
export async function d1() { return {}; }
export async function d2() { return {}; }
const router = new FunctionRouter("aws")
  .url("GET", "/b-x/{id}", a1)
  .url("POST", "/b-x/new", a2)
  .url("GET", "/b_x/{id}", b1)
  .url("POST", "/b_x/new", b2)
  .url("GET", "/B-x/{id}", c1)
  .url("POST", "/B-x/new", c2)
  .url("GET", "/b.x/{id}", d1)
  .url("POST", "/b.x/new", d2);
new CDN("aws", cert, { router });
