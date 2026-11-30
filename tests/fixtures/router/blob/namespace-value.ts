import { FunctionRouter } from "@cloudgear/functions";
import * as ns from "./stores";

const router = new FunctionRouter("aws");
export async function h() {
  const { store: s } = ns;
  return s.get("k");
}
router.url("GET", "/h", h);
