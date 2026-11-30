import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/ident", "./handlers/identifier.ts");
