import { FunctionRouter, response, VercelResponse } from "@cloudgear/functions";

export async function items(input: { id: string }) {
  return input;
}
export async function other() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items/{id}", items, { name: "a", options: { tracing: "Active" } }).url("POST", "/items/{id}", items, { name: "b", options: { tracing: "PassThrough" } });
