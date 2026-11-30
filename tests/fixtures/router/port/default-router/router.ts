import { FunctionRouter } from "@cloudgear/functions";
const router = new FunctionRouter("aws");
export async function base() {
  return {};
}
router.url("GET", "/base", base);
export { router as default };
