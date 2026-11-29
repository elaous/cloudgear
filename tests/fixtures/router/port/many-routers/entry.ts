import { FunctionRouter } from "@cloudgear/functions";
import "./b";
import "./c";

const router = new FunctionRouter("aws");
export async function e() {
  return {};
}
router.url("GET", "/e", e);
