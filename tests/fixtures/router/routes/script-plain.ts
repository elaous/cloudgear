import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/plain", "./handlers/plain.ts");
