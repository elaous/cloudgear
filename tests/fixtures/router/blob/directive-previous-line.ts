import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

const other = 1; // cloudgear: dry
const store = new BlobStore("aws", "://zzbucket");
const router = new FunctionRouter("aws");
export async function h() {
  return store.get("k");
}
router.url("GET", "/h", h);
