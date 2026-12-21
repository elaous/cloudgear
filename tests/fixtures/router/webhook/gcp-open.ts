import { FunctionRouter } from "@cloudgear/functions";

export async function hook() {
  return {};
}

new FunctionRouter("gcp", { project: "p" }).url("POST", "/hook", hook, { authenticated: "none" });
