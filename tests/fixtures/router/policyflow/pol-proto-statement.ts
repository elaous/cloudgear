import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const data = new BlobStore("aws", "://policyflow-data");

const p = new Policy("aws", { name: "p", document: { Version: "2012-10-17", Statement: [{ __proto__: { Effect: "Allow", Action: "s3:*", Resource: "x" } }] } });
export async function f() { return {}; }
new FunctionRouter("aws").url("GET", "/f", f, { policies: p });
