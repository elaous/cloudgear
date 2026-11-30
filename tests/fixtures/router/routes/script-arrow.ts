import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/arrow/{id}", "./handlers/arrow.ts");
