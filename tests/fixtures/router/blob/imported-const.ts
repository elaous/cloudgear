import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { BUCKET } from "./cfg";

const store = new BlobStore("aws", BUCKET);
const router = new FunctionRouter("aws");
export async function h() {
  return store.get("k");
}
router.url("GET", "/h", h);
