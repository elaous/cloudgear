import { FunctionRouter, response, VercelResponse } from "@cloudgear/functions";

export async function items(input: { id: string }) {
  return input;
}
export async function other() {
  return {};
}

new FunctionRouter("aws", { functionOptions: { tracing: "PassThrough", "env.B": "1" } }).url("GET", "/items/{id}", items, { options: { tracing: "Active", "env.A": "2" } }).url("GET", "/other", other);
