import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const data = new BlobStore("aws", "://policyflow-data");
const other = new BlobStore("aws", "://policyflow-other", { path: "sub" });

import { document } from "../policies/read-bucket.json";
const p = new Policy("aws", { name: "x", document });
export async function f() { return {}; }
new FunctionRouter("aws").url("GET", "/f", f);
