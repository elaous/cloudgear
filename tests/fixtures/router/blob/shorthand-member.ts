import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

const store = new BlobStore("aws", "://zzbucket");
const router = new FunctionRouter("aws");
const holder = {
  store,
  read() {
    return this.store.get("k");
  },
};
export async function h() {
  return holder.read();
}
router.url("GET", "/h", h);
