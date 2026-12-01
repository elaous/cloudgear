import { FunctionRouter } from "@cloudgear/functions";

export async function _hidden() {
  return {};
}

new FunctionRouter("gcp", {}).url("GET", "/f", _hidden);
