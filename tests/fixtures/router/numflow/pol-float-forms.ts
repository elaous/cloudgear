import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const p = new Policy("aws", { name: "flow", document: { Version: "2012-10-17", Statement: [{ Effect: "Allow", Action: "s3:*", Resource: "*", Condition: { NumericEquals: { "a": .5, "b": 5., "c": 1_000.5_5, "d": 0.0, "e": -0, "f": -0.0, "g": 1.50 } } }] } });
export async function f() { return {}; }
new FunctionRouter("aws").url("GET", "/f", f, { policies: p });
