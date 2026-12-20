import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/warm", "./handler.ts", { name: "warm" });
