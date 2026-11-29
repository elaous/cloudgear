import { FunctionRouter } from "@cloudgear/functions";
interface In {
  id: string;
}
const router = new FunctionRouter("aws");
export async function h(x: In | undefined) {
  return x;
}
router.url("GET", "/a/{id}", h);
