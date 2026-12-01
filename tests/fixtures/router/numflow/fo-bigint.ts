import { FunctionRouter } from "@cloudgear/functions";

export async function f() { return {}; }
new FunctionRouter("aws", { functionOptions: { "env.A": 10n } }).url("GET", "/f", f);
