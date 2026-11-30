import { FunctionRouter } from "@cloudgear/functions";

class Api {
  async list() { return {}; }
}
const api = new Api();
new FunctionRouter("aws").url("GET", "/list", api.list);
