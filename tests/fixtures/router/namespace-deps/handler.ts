import * as store from "./store.ts";
import { warm } from "./warm.ts";

export default async function handler() {
  return warm({ store });
}
