import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const data = new BlobStore("aws", "://policyflow-data");
const other = new BlobStore("aws", "://policyflow-other", { path: "sub" });

export class Api {
  @policy(data, { permissions: [permissions.Get] })
  @policy(other, { permissions: [permissions.List, permissions.Delete] })
  static async read() { return data.getText("a"); }
}
new FunctionRouter("aws").url("GET", "/read", Api.read);
