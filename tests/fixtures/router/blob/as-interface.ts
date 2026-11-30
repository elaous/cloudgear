import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

const store = new BlobStore("aws", "://zzbucket");
interface Reader {
  read(): unknown;
}
class Repo implements Reader {
  read() {
    return store.get("k");
  }
}
const router = new FunctionRouter("aws");
export async function h() {
  const r = new Repo() as unknown as Reader;
  return r.read();
}
router.url("GET", "/h", h);
