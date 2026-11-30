import { FunctionRouter } from "@cloudgear/functions";

export class C { m() { return {}; } }
export const x = new C();
new FunctionRouter("aws").url("GET", "/a", C.m);
