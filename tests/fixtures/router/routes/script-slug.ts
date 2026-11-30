import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/slug", "./handlers/api/v/[slug].ts");
