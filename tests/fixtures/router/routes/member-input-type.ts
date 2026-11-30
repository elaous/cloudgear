import { FunctionRouter } from "@cloudgear/functions";

export const handlers = {
  get: async (input: { id: string }) => input,
};
new FunctionRouter("aws").url("GET", "/x/{id}", handlers.get);
