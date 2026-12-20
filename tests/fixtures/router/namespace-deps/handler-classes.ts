import * as classes from "./classes.ts";
import { warm } from "./warm.ts";

export default async function handler() {
  return warm({ classes } as never);
}
