import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/missing", "./handlers/missing.ts");
