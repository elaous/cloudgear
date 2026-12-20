import { Child } from "./constructed.ts";

export default async function handler() {
  return new Child();
}
