import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url(`GET`, "/tm", "./handlers/plain.ts");
