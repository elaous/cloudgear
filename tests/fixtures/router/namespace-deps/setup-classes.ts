import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/warm", "./handler-classes.ts", { name: "warm" });
