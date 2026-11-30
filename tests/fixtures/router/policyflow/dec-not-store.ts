import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const data = new BlobStore("aws", "://policyflow-data");
const other = new BlobStore("aws", "://policyflow-other", { path: "sub" });

const notAStore = 5;
export class Api {
  @policy(notAStore, { permissions: [permissions.Get] })
  static async read() { return 1; }
}
new FunctionRouter("aws").url("GET", "/read", Api.read);
