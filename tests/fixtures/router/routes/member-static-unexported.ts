import { FunctionRouter } from "@cloudgear/functions";

class Api {
  static async list() { return {}; }
}
new FunctionRouter("aws").url("GET", "/list", Api.list);
