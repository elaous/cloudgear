import { FunctionRouter } from "@cloudgear/functions";

export const handlers = {
  list: async () => ({}),
  async create(input: { name: string }) { return input; },
  plain: function () { return {}; },
};
new FunctionRouter("aws").url("GET", "/list", handlers.list).url("POST", "/create", handlers.create).url("GET", "/plain", handlers.plain);
