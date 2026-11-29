import { Base } from "./lib/base";
import { Plain, Sub } from "./lib/sub";

export function inherited() {
  return new Sub().go();
}

export function inheritedOnly() {
  return new Plain().go();
}

export function ownMethod() {
  return new Sub().own();
}

export function statics() {
  return Base.st();
}
