import { FunctionRouter } from "@cloudgear/functions";

export const handlers = {
  get: async (input: { name: string }) => input,
};
new FunctionRouter("aws").url("GET", "/x/{id}", handlers.get);
