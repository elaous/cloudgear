import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/one", "./handlers/plain.ts", { name: "first" });
