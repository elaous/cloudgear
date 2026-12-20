import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/constructed", "./handler-constructed.ts", { name: "constructed" });
