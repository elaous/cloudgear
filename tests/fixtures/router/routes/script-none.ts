import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/none", "./handlers/none.ts");
