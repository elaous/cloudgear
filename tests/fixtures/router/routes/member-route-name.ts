import { FunctionRouter } from "@cloudgear/functions";

export const handlers = { list: async () => ({}), other: async () => ({}) };
new FunctionRouter("aws").url("GET", "/list", handlers.list).url("GET", "/other", handlers.other);
