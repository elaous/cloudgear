import { FunctionRouter } from "@cloudgear/functions";

const router = new FunctionRouter("aws");
export async function h() {
  const m = await import("./lazy");
  return m.lazy.get("k");
}
router.url("GET", "/h", h);
