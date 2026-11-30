import { FunctionRouter } from "@cloudgear/functions";

export const handlers = { list: 5 };
new FunctionRouter("aws").url("GET", "/list", handlers.list);
