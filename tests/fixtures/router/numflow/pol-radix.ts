import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const p = new Policy("aws", { name: "flow", document: { Version: "2012-10-17", Statement: [{ Effect: "Allow", Action: "s3:*", Resource: "*", Condition: { NumericEquals: { "a": 0b101, "b": 0o17, "c": 0xFF, "d": 0XaB, "e": 0xFFFFFFFFFFFFFFFFFF } } }] } });
export async function f() { return {}; }
new FunctionRouter("aws").url("GET", "/f", f, { policies: p });
