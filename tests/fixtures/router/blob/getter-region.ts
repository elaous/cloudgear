import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

const store = new BlobStore("aws", "://zzbucket", { get region() { return "eu-west-1"; } });
const router = new FunctionRouter("aws");
export async function h() {
  return store.get("k");
}
router.url("GET", "/h", h);
