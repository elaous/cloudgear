import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("POST", "/named", "./handlers/named.ts");
