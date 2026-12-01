import { FunctionRouter } from "@cloudgear/functions";

export async function f() { return {}; }
new FunctionRouter("aws", { functionOptions: { "env.A": 5., "env.B": .5, "env.C": 1_000 } }).url("GET", "/f", f);
