import { FunctionRouter } from "@cloudgear/functions";

export async function f() {
  return {};
}

new FunctionRouter("gcp", { project: "BAD" }).url("GET", "/f", f);
