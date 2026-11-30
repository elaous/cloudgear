import { BlobStore, permissions, policy } from "@cloudgear/blob";
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";

const data = new BlobStore("aws", "://policyflow-data");
const other = new BlobStore("aws", "://policyflow-other", { path: "sub" });

const mine = { Get: 1 };
export class Api {
  @policy(data, { permissions: [mine.Get] })
  static async read() { return 1; }
}
new FunctionRouter("aws").url("GET", "/read", Api.read);
