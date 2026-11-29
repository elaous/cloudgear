import { FunctionRouter } from "@cloudgear/functions";
const router = new FunctionRouter("aws");
export async function h(x = { other: "1" }) {
  return x;
}
router.url("GET", "/a/{id}", h);
