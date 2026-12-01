import { FunctionRouter } from "@cloudgear/functions";

export async function f() {
  return {};
}

new FunctionRouter("gcp", { functionOptions: { tracing: "Active" } }).url("GET", "/f", f);
