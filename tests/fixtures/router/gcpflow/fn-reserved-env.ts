import { FunctionRouter } from "@cloudgear/functions";

export async function f() {
  return {};
}

new FunctionRouter("gcp", { functionOptions: { "env.GOOGLE_X": "1" } }).url("GET", "/f", f);
