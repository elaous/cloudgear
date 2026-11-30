import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/esc", `./handlers/plain.ts`);
