import * as store from "./reexport.ts";
import { warm } from "./warm.ts";

export default async function handler() {
  return warm({ store });
}
