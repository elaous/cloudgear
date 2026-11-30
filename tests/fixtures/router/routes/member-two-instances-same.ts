import { FunctionRouter } from "@cloudgear/functions";

class Api {
  async list() { return {}; }
}
export const one = new Api();
export const two = new Api();
new FunctionRouter("aws").url("GET", "/one", one.list).url("GET", "/again", two.list);
