import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const data = new BlobStore("aws", "://policyflow-data");
const other = new BlobStore("aws", "://policyflow-other", { path: "sub" });

const p = new Policy("aws", { name: "flow", document: { Version: "2012-10-17", Statement: [{ Effect: "Allow", Action: ["s3:Get*", "*"], Resource: ["*", "arn:aws:s3:::my-*/x", "arn:aws:s3:::fine/*", "arn:aws:dynamodb:*:*:table/*"] }, { Effect: "Deny", Action: "*", Resource: "*" }] } });
export async function f() { return {}; }
new FunctionRouter("aws").url("GET", "/f", f, { policies: p });
