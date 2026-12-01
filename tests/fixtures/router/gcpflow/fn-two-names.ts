import { FunctionRouter } from "@cloudgear/functions";

export async function a() {
  return {};
}
export async function A() {
  return {};
}

new FunctionRouter("gcp").url("GET", "/a", a).url("GET", "/b", A);
