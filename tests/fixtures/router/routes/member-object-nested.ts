import { FunctionRouter } from "@cloudgear/functions";

export const api = { v1: { list: async () => ({}) } };
new FunctionRouter("aws").url("GET", "/list", api.v1.list);
