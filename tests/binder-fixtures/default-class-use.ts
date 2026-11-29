import Svc from "./lib/defclass";

export function viaDefaultClass() {
  return new Svc().run();
}
