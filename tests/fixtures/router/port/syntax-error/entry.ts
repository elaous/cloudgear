import { FunctionRouter } from "@cloudgear/functions";
import "./broken";
const router = new FunctionRouter("aws");
export async function h() {
  return {};
}
router.url("GET", "/h", h);
