import { FunctionRouter } from "@cloudgear/functions";

export async function f() {
  return {};
}

new FunctionRouter("gcp", { region: "europe-west-9" }).url("GET", "/f", f);
