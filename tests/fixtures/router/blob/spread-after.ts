import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

const rest = {};
const store = new BlobStore("aws", "://zzbucket", { path: "a", region: "eu-west-1", ...rest });
const router = new FunctionRouter("aws");
export async function h() {
  return store.get("k");
}
router.url("GET", "/h", h);
