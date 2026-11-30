import { FunctionRouter } from "@cloudgear/functions";

export const handlers = { get: async () => ({}) };
export async function handlersGet() { return {}; }
new FunctionRouter("aws").url("GET", "/a", handlers.get, { name: "a" }).url("GET", "/b", handlersGet, { name: "b" });
