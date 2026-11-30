import { FunctionRouter } from "@cloudgear/functions";
import * as ns from "./lib-c";

export const x = new ns.C();
new FunctionRouter("aws").url("GET", "/a", x.m);
