import { FunctionRouter } from "@cloudgear/functions";
const router = new FunctionRouter("aws");
export async function h() {
  return {};
}
router.url("GET", "/\u{1F600}/\ud83d\ude00/\x41/\b", h);
