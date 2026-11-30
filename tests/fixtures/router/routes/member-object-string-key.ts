import { FunctionRouter } from "@cloudgear/functions";

export const handlers = { "list-all": async () => ({}) };
new FunctionRouter("aws").url("GET", "/list", handlers["list-all"]);
