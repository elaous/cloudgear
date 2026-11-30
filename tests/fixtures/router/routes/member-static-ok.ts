import { FunctionRouter } from "@cloudgear/functions";

export class Api {
  static async list() { return {}; }
  static async create() { return {}; }
}
new FunctionRouter("aws").url("GET", "/list", Api.list).url("POST", "/create", Api.create);
