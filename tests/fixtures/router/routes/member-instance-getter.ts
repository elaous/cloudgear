import { FunctionRouter } from "@cloudgear/functions";

class Api {
  get list() { return async () => ({}); }
}
export const api = new Api();
new FunctionRouter("aws").url("GET", "/list", api.list);
