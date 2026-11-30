import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

const store = new BlobStore("aws", "://zzbucket");
class R {
  m(a: string): void;
  m(a: number): void;
  m(a: string | number) {
    store.delete("k");
  }
}
const router = new FunctionRouter("aws");
export async function h() {
  new R().m("a");
  return {};
}
router.url("GET", "/h", h);
