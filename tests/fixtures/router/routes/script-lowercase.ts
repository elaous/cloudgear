import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("get", "/lower", "./handlers/plain.ts");
