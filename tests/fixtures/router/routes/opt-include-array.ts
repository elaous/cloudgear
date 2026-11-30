import { FunctionRouter, response, VercelResponse } from "@cloudgear/functions";

export async function items(input: { id: string }) {
  return input;
}
export async function other() {
  return {};
}

new FunctionRouter("aws").url("GET", "/items/{id}", items, { include: ["./assets/b.txt", "assets/a.txt", "./assets"] });
