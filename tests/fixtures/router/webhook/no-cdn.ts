import { FunctionRouter } from "@cloudgear/functions";

export async function hook() {
  return {};
}

new FunctionRouter("aws").url("POST", "/hook", hook, { authenticated: "none" });
