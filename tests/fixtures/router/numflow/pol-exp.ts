import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const p = new Policy("aws", { name: "flow", document: { Version: "2012-10-17", Statement: [{ Effect: "Allow", Action: "s3:*", Resource: "*", Condition: { NumericEquals: { "a": 1e3, "b": 1.5e25, "c": 2e-7, "d": 3e21, "e": 1E+2 } } }] } });
export async function f() { return {}; }
new FunctionRouter("aws").url("GET", "/f", f, { policies: p });
