import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

const store = new BlobStore("aws", "://zzbucket");
class Repo {
  write() {
    return store.put("k", "v");
  }
}
const makeArrow = () => new Repo();
const router = new FunctionRouter("aws");
export async function h() {
  return makeArrow().write();
}
router.url("GET", "/h", h);
