import { FunctionRouter } from "@cloudgear/functions";

export class Api {
  async list() { return {}; }
}
new FunctionRouter("aws").url("GET", "/list", new Api().list);
