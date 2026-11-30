import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/root", "handlers/plain.ts");
