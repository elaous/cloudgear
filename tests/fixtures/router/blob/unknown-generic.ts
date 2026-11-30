import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

const store = new BlobStore("aws", "://zzbucket");
class Repo {
  write() {
    return store.put("k", "v");
  }
}
function id<T>(x: T): T {
  return x;
}
const router = new FunctionRouter("aws");
export async function h() {
  return id(new Repo()).write();
}
router.url("GET", "/h", h);
