import { FunctionRouter } from "@cloudgear/functions";

class Api {
  async list() { return {}; }
  async create() { return {}; }
}
export const api = new Api();
new FunctionRouter("aws").url("GET", "/list", api.list).url("POST", "/create", api.create);
