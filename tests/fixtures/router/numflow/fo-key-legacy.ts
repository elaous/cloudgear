import { FunctionRouter } from "@cloudgear/functions";

export async function f() { return {}; }
new FunctionRouter("aws", { functionOptions: { 017: "x" } }).url("GET", "/f", f);
