import { FunctionRouter } from "@cloudgear/functions";

export async function f() { return {}; }
new FunctionRouter("aws", { functionOptions: { "env.A": 1e21, "env.B": 1.5e22 } }).url("GET", "/f", f);
