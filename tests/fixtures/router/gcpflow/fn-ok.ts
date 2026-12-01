import { FunctionRouter } from "@cloudgear/functions";

export async function f() {
  return {};
}

new FunctionRouter("gcp", { project: "my-proj-123", region: "us-central1", functionOptions: { max_instances: 5, "env.MODE": "fast" } }).url("GET", "/f", f);
