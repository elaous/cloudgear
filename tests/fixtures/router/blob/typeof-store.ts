import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

const store = new BlobStore("aws", "://zzbucket");
const router = new FunctionRouter("aws");
export async function h() {
  let x: typeof store | undefined;
  return x;
}
router.url("GET", "/h", h);
