import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/nf", "./handlers/notfunction.ts");
