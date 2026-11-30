import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

const store = new BlobStore("aws", "://zzbucket");
class Repo {
  remove() {
    return store.delete("k");
  }
}
const router = new FunctionRouter("aws");
export async function h() {
  const [r] = [new Repo()];
  return r!.remove();
}
router.url("GET", "/h", h);
