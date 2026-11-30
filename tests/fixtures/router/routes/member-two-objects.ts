import { FunctionRouter } from "@cloudgear/functions";

export const a = { get: async () => ({}) };
export const b = { get: async () => ({ b: true }) };
new FunctionRouter("aws").url("GET", "/a", a.get, { name: "a" }).url("GET", "/b", b.get, { name: "b" });
