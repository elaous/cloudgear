import { FunctionRouter } from "@cloudgear/functions";

class Api {
  async list() { return {}; }
}
export const one = new Api();
const alias = one;
new FunctionRouter("aws").url("GET", "/one", alias.list);
