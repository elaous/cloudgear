import { FunctionRouter } from "@cloudgear/functions";

export async function f() {
  return {};
}

new FunctionRouter("gcp", { project: "my-proj-123" }).url("GET", "/f", f, { options: { max_instances: 3 } });
