import { FunctionRouter } from "@cloudgear/functions";
export const router = new FunctionRouter("aws");
export async function base() {
  return {};
}
router.url("GET", "/base", base);
