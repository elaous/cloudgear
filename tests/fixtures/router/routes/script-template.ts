import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/tpl", `./handlers/plain.ts`);
