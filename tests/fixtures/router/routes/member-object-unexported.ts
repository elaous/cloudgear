import { FunctionRouter } from "@cloudgear/functions";

const handlers = { list: async () => ({}) };
new FunctionRouter("aws").url("GET", "/list", handlers.list);
