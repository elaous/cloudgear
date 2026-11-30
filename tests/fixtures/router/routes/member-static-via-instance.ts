import { FunctionRouter } from "@cloudgear/functions";

class C { static m() { return {}; } }
export const x = new C();
new FunctionRouter("aws").url("GET", "/a", x.m);
