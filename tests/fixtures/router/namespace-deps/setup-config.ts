import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/config", "./handler-config.ts", { name: "config" });
