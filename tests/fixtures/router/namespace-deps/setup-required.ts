import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/required", "./handler-required.ts", { name: "required" });
