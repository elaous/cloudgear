import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const data = new BlobStore("aws", "://policyflow-data");
const other = new BlobStore("aws", "://policyflow-other", { path: "sub" });

export class Api {
  @policy(other, { permissions: [permissions.Get] })
  static async read() { return [data.getText("a"), other.getText("b"), data.put("a", "b")]; }
}
new FunctionRouter("aws").url("GET", "/read", Api.read);
