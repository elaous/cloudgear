import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/warm", "./handler-reexport.ts", { name: "warm" });
