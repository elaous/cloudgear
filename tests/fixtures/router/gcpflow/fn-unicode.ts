import { FunctionRouter } from "@cloudgear/functions";

export async function İstanbul() {
  return {};
}

new FunctionRouter("gcp", { project: "my-proj-123" }).url("GET", "/f", İstanbul);
