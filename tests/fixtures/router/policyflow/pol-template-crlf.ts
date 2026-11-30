import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const p = new Policy("aws", { name: "p", document: { Version: "2012-10-17", Statement: [{ Effect: "Allow", Action: "s3:*", Resource: `a
bc
d` }] } });
export async function f() { return {}; }
new FunctionRouter("aws").url("GET", "/f", f, { policies: p });
