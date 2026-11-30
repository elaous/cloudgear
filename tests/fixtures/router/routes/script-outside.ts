import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/out", "../../../../package.json");
