import { FunctionRouter } from "@cloudgear/functions";
const router = new FunctionRouter("aws");
export { impl as zeta };
export function impl() {
  return {};
}
export { impl as alpha };
router.url("GET", "/x", impl);
