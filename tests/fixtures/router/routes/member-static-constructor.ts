import { FunctionRouter } from "@cloudgear/functions";

export class C { static constructor() { return {}; } }
new FunctionRouter("aws").url("GET", "/a", C.constructor);
