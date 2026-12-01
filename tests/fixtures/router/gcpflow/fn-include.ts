import { FunctionRouter } from "@cloudgear/functions";

export async function f() {
  return {};
}

new FunctionRouter("gcp", {}).url("GET", "/f", f, { include: ["package.json"] });
