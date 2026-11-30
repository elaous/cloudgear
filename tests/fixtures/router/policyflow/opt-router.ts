import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const data = new BlobStore("aws", "://policyflow-data");
const other = new BlobStore("aws", "://policyflow-other", { path: "sub" });

const a = new Policy("aws", { name: "a", document: { Version: "2012-10-17", Statement: [{ Effect: "Allow", Action: "s3:*", Resource: "*" }] } });
const b = new Policy("aws", { name: "b", document: { Version: "2012-10-17", Statement: [{ Effect: "Allow", Action: "s3:Get*", Resource: "*" }] } });
export async function f() { return {}; }
export async function g() { return {}; }
new FunctionRouter("aws", { policies: [a, b] }).url("GET", "/f", f, { policies: [b, a] }).url("GET", "/g", g, { policies: b });
