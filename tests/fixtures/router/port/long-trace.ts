import { FunctionRouter } from "@cloudgear/functions";
declare function register(r: unknown, note: string): void;
const router = new FunctionRouter("aws");
export async function h() {
  return {};
}
router.url("GET", "/h", h);
register(router, "éééééééééééééééééééééééééééééééééééééééééééééééééééééééééééé");
