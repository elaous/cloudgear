import { FunctionRouter } from "@cloudgear/functions";

export async function f() { return {}; }
new FunctionRouter("aws", { functionOptions: { "env.A": 1e-7 } }).url("GET", "/f", f);
