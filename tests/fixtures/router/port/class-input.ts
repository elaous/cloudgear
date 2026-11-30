import { FunctionRouter } from "@cloudgear/functions";
class In {
  static id = 1;
}
const router = new FunctionRouter("aws");
export async function h(x: In) {
  return x;
}
router.url("GET", "/a/{id}", h);
