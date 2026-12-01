import { FunctionRouter } from "@cloudgear/functions";

export async function f() {
  return {};
}

new FunctionRouter("gcp", { functionOptions: { max_instances: 0 } }).url("GET", "/f", f);
