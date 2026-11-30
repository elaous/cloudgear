import { FunctionRouter } from "@cloudgear/functions";

export class Api {
  static async #hidden() { return {}; }
  static async visible() { return {}; }
}
new FunctionRouter("aws").url("GET", "/v", Api.visible);
