import { FunctionRouter } from "@cloudgear/functions";
import "no-such-package-zz";
const router = new FunctionRouter("aws");
export async function h() {
  return {};
}
router.url("GET", "/h", h);
