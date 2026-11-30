import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/req", "./handlers/arrow.ts", { request: true });
