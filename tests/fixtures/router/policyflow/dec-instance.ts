import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const data = new BlobStore("aws", "://policyflow-data");
const other = new BlobStore("aws", "://policyflow-other", { path: "sub" });

class Api {
  @policy(other, { permissions: [permissions.Get] })
  async read() { return other.getText("x"); }
}
export const api = new Api();
new FunctionRouter("aws").url("GET", "/read", api.read);
