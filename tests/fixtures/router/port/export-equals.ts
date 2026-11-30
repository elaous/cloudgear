import { FunctionRouter } from "@cloudgear/functions";
const router = new FunctionRouter("aws");
export async function h() {
  return {};
}
router.url("GET", "/h", h);
export = router;
