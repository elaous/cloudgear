import { FunctionRouter } from "@cloudgear/functions";

export class Api {
  static list(a: string): Promise<object>;
  static list(a: number): Promise<object>;
  static async list(a: unknown) { return {}; }
}
new FunctionRouter("aws").url("GET", "/list", Api.list);
