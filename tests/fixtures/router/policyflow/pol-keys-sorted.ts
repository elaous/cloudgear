import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const data = new BlobStore("aws", "://policyflow-data");
const other = new BlobStore("aws", "://policyflow-other", { path: "sub" });

const p = new Policy("aws", { name: "flow", document: { Statement: [{ Resource: "*", Action: "s3:GetObject", Effect: "Allow", Condition: { StringEquals: { "b": "1", "a": "2", "10": "x", "9": "y" } }, Sid: "z" }], Version: "2012-10-17" } });
export async function f() { return {}; }
new FunctionRouter("aws").url("GET", "/f", f, { policies: p });
