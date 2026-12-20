import * as required from "./required.ts";
import { warm } from "./warm.ts";

export default async function handler() {
  return warm({ required } as never);
}
