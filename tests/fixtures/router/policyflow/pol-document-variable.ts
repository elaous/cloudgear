import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const data = new BlobStore("aws", "://policyflow-data");
const other = new BlobStore("aws", "://policyflow-other", { path: "sub" });

const doc = { Version: "2012-10-17", Statement: [] };
const p = new Policy("aws", { name: "x", document: doc });
export async function f() { return {}; }
new FunctionRouter("aws").url("GET", "/f", f);
