import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

const store = new BlobStore("aws", "://zzbucket");
class Repo {
  get s() {
    return store.get("k");
  }
}
const router = new FunctionRouter("aws");
export async function h() {
  return new Repo().s;
}
router.url("GET", "/h", h);
