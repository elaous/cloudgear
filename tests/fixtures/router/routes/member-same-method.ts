import { FunctionRouter } from "@cloudgear/functions";

export const a = { run: async () => ({}) };
export class B {
  static async run() { return {}; }
}
export async function run() { return {}; }
new FunctionRouter("aws").url("GET", "/a", a.run, { name: "a" }).url("GET", "/b", B.run, { name: "b" }).url("GET", "/c", run, { name: "c" });
