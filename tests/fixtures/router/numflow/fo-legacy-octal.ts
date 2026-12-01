import { FunctionRouter } from "@cloudgear/functions";

export async function f() { return {}; }
new FunctionRouter("aws", { functionOptions: { "env.A": 017 } }).url("GET", "/f", f);
