import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

var dup = new BlobStore("aws", "://zzbucket");
var dup = new BlobStore("aws", "://zzbucket");
const router = new FunctionRouter("aws");
export async function h() {
  return dup.get("k");
}
router.url("GET", "/h", h);
