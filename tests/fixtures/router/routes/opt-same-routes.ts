import { FunctionRouter, response, VercelResponse } from "@cloudgear/functions";

export async function items(input: { id: string }) {
  return input;
}
export async function other() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items/{id}", items, { name: "a", include: "./assets/a.txt", request: true }).url("POST", "/items/{id}", items, { name: "b", request: true, include: "./assets/a.txt" });
