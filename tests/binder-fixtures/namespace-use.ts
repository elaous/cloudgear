import { help, helpers } from "./lib/ns";

export function viaNamespace() {
  return helpers.help();
}

export function viaStar() {
  return help();
}
