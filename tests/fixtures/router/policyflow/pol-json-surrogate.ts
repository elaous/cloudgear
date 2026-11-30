import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const data = new BlobStore("aws", "://policyflow-data");

import document from "./surrogate.json";
const p = new Policy("aws", { name: "p", document });
export async function f() { return {}; }
new FunctionRouter("aws").url("GET", "/f", f, { policies: p });
